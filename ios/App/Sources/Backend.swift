import Foundation
import CryptoKit

/// Online side of the game. Offline-first: nothing here blocks play; failures are retried on the next launch,
/// foreground or level completion (design/03 §1, design/02 §7).
@MainActor
final class Backend: ObservableObject {
    /// Last balances the server confirmed; `balance(_:)` adds the ops not yet synced.
    @Published private(set) var wallets: [String: Int] { didSet { save(wallets, "inventory.wallets") } }
    @Published private(set) var pendingOps: [Wire.InventoryOp] { didSet { save(pendingOps, "inventory.pending") } }
    /// Gift from the level just solved, for the win banner.
    @Published private(set) var lastReward: LevelReward?
    @Published private(set) var entitlements: [Wire.Entitlement] = []
    /// Owned cosmetics as the server last said (offline: the cached list).
    @Published private(set) var cosmetics: [Wire.Cosmetic] { didSet { save(cosmetics, "cosmetics") } }
    /// Chosen on this device. There is no equip endpoint yet (design/09 §Backend), so the server's `isEquipped` is
    /// only the starting point.
    @Published var equippedTheme: String? { didSet { defaults.set(equippedTheme, forKey: "theme.equipped") } }
    /// Linked to Sign in with Apple on this device. Bootstrap doesn't say yet (design/09 §Backend).
    @Published private(set) var appleLinked: Bool { didSet { defaults.set(appleLinked, forKey: "account.apple") } }
    @Published private(set) var config: [String: JSONValue]
    @Published private(set) var online = false
    /// Daily solves the server hasn't acked yet (design/06 §2: up to 72 h late still counts for the streak).
    @Published private(set) var pendingDaily: [Wire.DailyResult] { didSet { save(pendingDaily, "daily.pending") } }
    /// Streak as the server last said (it decides `streak_eligible` and the weekly freeze).
    @Published private(set) var currentStreak: Int { didSet { defaults.set(currentStreak, forKey: "streak.current") } }
    @Published private(set) var maxStreak: Int { didSet { defaults.set(maxStreak, forKey: "streak.max") } }
    @Published private(set) var lastDailyDate: String? { didSet { defaults.set(lastDailyDate, forKey: "streak.lastDaily") } }
    /// Tier-1 hints used today (design/02 §3: 3 a day, Plus unlimited), counted only while `economy.hints` is on.
    @Published private(set) var hintFreeDay: String? { didSet { defaults.set(hintFreeDay, forKey: "hints.freeDay") } }
    @Published private(set) var hintFreeUsed: Int { didSet { defaults.set(hintFreeUsed, forKey: "hints.freeUsed") } }
    /// Set when a paywall trigger fires; RootView presents it (design/02 §6: max 1 per session).
    @Published var paywall: PaywallTrigger?
    private var paywallShownThisSession = false

    private let api = APIClient.shared
    private let defaults: UserDefaults
    private weak var store: LevelStore?
    private weak var daily: DailyStore?
    private var syncing = false
    private var syncAgain = false

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        wallets = Self.load(defaults, "inventory.wallets") ?? [:]
        pendingOps = Self.load(defaults, "inventory.pending") ?? []
        cosmetics = Self.load(defaults, "cosmetics") ?? []
        equippedTheme = defaults.string(forKey: "theme.equipped")
        appleLinked = defaults.bool(forKey: "account.apple")
        pendingDaily = Self.load(defaults, "daily.pending") ?? []
        currentStreak = defaults.integer(forKey: "streak.current")
        maxStreak = defaults.integer(forKey: "streak.max")
        lastDailyDate = defaults.string(forKey: "streak.lastDaily")
        hintFreeDay = defaults.string(forKey: "hints.freeDay")
        hintFreeUsed = defaults.integer(forKey: "hints.freeUsed")
        config = (defaults.data(forKey: "config.values")).flatMap { try? JSONDecoder().decode([String: JSONValue].self, from: $0) } ?? [:]
    }

    var hasPlusOnServer: Bool {
        entitlements.contains { $0.key == "plus" && ($0.expiresAt.map { $0 > Date() } ?? true) }
    }

    /// Paywall stays hidden until Plus unlocks something real (ads, Daily archive, tier-1 cap). Remote config
    /// `paywall.plus` = {"enabled": true} turns it on.
    var paywallEnabled: Bool { config["paywall.plus"]?["enabled"]?.bool ?? false }

    func attach(_ store: LevelStore, daily: DailyStore? = nil) {
        self.store = store
        self.daily = daily
        store.didComplete = { [weak self] id, fresh in self?.levelCompleted(id, fresh: fresh) }
    }

    // MARK: Bootstrap and sync

    func refresh() async {
        let tz = TimeZone.current.secondsFromGMT() / 60
        var q = ["tz_offset_min": String(tz), "app_build": String(AppConfig.build), "platform": "ios"]
        if let c = Locale.current.region?.identifier, c.count == 2 { q["country"] = c }
        if let etag = defaults.string(forKey: "config.etag"), !config.isEmpty { q["config_etag"] = etag }
        do {
            let b: Wire.Bootstrap = try await api.get("v1/bootstrap", query: q)
            online = true
            wallets = b.wallets
            entitlements = b.entitlements
            cosmetics = b.cosmetics
            apply(b.progress)
            if b.config.unchanged != true, let values = b.config.values {
                config = values
                defaults.set(try? JSONEncoder().encode(values), forKey: "config.values")
                defaults.set(b.config.etag, forKey: "config.etag")
            }
            store?.restore(upTo: b.progress.highestLevel)
            if !pendingOps.isEmpty || !pendingDaily.isEmpty { await sync() }
            else if let s = store, s.highestCompleted > b.progress.highestLevel || s.completed.count > b.progress.levelsCompleted {
                await sync()
            }
        } catch {
            online = false
        }
    }

    /// Progress only goes up on the server (GREATEST), so no sync_version check is needed and a retry is harmless.
    func sync() async {
        guard let store else { return }
        if syncing { syncAgain = true; return }
        syncing = true
        defer { syncing = false }
        repeat {
            syncAgain = false
            let ops = Array(pendingOps.prefix(200))
            let days = Array(pendingDaily.prefix(31))
            var progress = Wire.ProgressSync(highestLevel: store.highestCompleted, levelsCompleted: store.completed.count)
            if hintEconomy, hintFreeDay == Self.localDay() {
                progress.hintFreeDay = hintFreeDay
                progress.hintFreeUsed = hintFreeUsed
            }
            let req = Wire.SyncRequest(requestId: UUID().uuidString, tzOffsetMin: TimeZone.current.secondsFromGMT() / 60,
                                       inventoryOps: ops.isEmpty ? nil : ops, progress: progress,
                                       dailyResults: days.isEmpty ? nil : days)
            do {
                let r: Wire.SyncResponse = try await api.post("v1/sync", req)
                online = true
                // Response wallets already include `ops`; replays are no-ops on the server.
                pendingOps.removeAll { ops.contains($0) }
                // Every acked Daily is done with: accepted, replayed, or refused for good (bad hash, no such puzzle).
                let acked = Set(r.dailyResults.map(\.puzzleDate))
                pendingDaily.removeAll { d in days.contains(d) && acked.contains(d.puzzleDate) }
                wallets = r.wallets
                apply(r.progress)
                store.restore(upTo: r.progress.highestLevel)
                if !pendingOps.isEmpty || pendingDaily.contains(where: { !days.contains($0) }) { syncAgain = true }
            } catch APIError.server(status: 400, code: "invalid_request", body: _) where !ops.isEmpty || !days.isEmpty {
                // A rejected batch must not block every later sync. Gifts are the likely cause (remote config changed
                // `levels.rewards`): drop those first and keep the player's spends; drop spends only if they alone fail,
                // and Daily results last (the server checks their fields, so a bad one would fail every sync).
                let gifts = ops.filter { $0.reason == "reward" }
                if !ops.isEmpty { pendingOps.removeAll { (gifts.isEmpty ? ops : gifts).contains($0) } }
                else { pendingDaily.removeAll { days.contains($0) } }
                syncAgain = true
            } catch {
                online = false
                return
            }
        } while syncAgain
    }

    /// Gifts only on a first solve: a replay after a reinstall (progress restored from the server) must not show one.
    private func levelCompleted(_ id: String, fresh: Bool) {
        if fresh { grantReward(id) }
        Task { await sync() }
        if id == "L50" && fresh { trigger(.level50) }
    }

    func trigger(_ t: PaywallTrigger) {
        guard paywallEnabled, !paywallShownThisSession, !hasPlusOnServer else { return }
        paywallShownThisSession = true
        paywall = t
    }

    func applyVerify(_ r: Wire.VerifyResponse) {
        wallets = r.wallets
        entitlements = r.entitlements
    }

    // MARK: Items (design/02 §2–3)

    func balance(_ item: Item) -> Int {
        max(0, (wallets[item.rawValue] ?? 0) + pendingOps.filter { $0.itemType == item.rawValue }.reduce(0) { $0 + $1.delta })
    }

    /// Spends one item now; the server hears about it on the next sync (it clamps at 0, never errors).
    /// `level` is nil in the Daily.
    @discardableResult
    func use(_ item: Item, level: String?) -> Bool {
        guard balance(item) > 0 else { return false }
        pendingOps.append(.init(requestId: UUID().uuidString, itemType: item.rawValue, delta: -1, reason: "use",
                                levelRef: level, clientCreatedAt: Date()))
        Task { await sync() }
        return true
    }

    /// Level gifts (remote config `levels.rewards`, defaults = server defaults). Granted once per level per device;
    /// the server dedupes across devices with its own request id.
    private func grantReward(_ id: String) {
        var done = Set(defaults.stringArray(forKey: "inventory.rewarded") ?? [])
        guard !done.contains(id), let reward = LevelReward.lookup(id, config: config["levels.rewards"]) else { return }
        done.insert(id)
        defaults.set(Array(done), forKey: "inventory.rewarded")
        pendingOps.append(.init(requestId: UUID().uuidString, itemType: reward.item.rawValue, delta: reward.qty, reason: "reward",
                                levelRef: id, clientCreatedAt: Date()))
        lastReward = reward
    }

    private func save<T: Encodable>(_ v: T, _ key: String) { defaults.set(try? JSONEncoder().encode(v), forKey: key) }
    private static func load<T: Decodable>(_ d: UserDefaults, _ key: String) -> T? {
        d.data(forKey: key).flatMap { try? JSONDecoder().decode(T.self, from: $0) }
    }

    #if DEBUG
    func seedForUITest(wallets: [String: Int]) { self.wallets = wallets }
    #endif

    // MARK: Hint economy (design/02 §3, §8)

    /// Off until ads exist and hint packs are in `shop.products`; until then every hint tier stays free.
    var hintEconomy: Bool { config["economy.hints"]?["enabled"]?.bool ?? false }
    var tier1DailyCap: Int { config["economy.free"]?["tier1_daily_cap"]?.int ?? 3 }
    var freeHintsLeft: Int { max(0, tier1DailyCap - (hintFreeDay == Self.localDay() ? hintFreeUsed : 0)) }

    /// Counts one tier-1 hint against today's free ones. False when none are left.
    func takeFreeHint() -> Bool {
        let today = Self.localDay()
        if hintFreeDay != today { hintFreeDay = today; hintFreeUsed = 0 }
        guard hintFreeUsed < tier1DailyCap else { return false }
        hintFreeUsed += 1
        return true
    }

    /// Server progress: streak, and today's tier-1 count from another device (the higher one wins, as the server's does).
    private func apply(_ p: Wire.Progress) {
        currentStreak = p.currentStreak
        maxStreak = p.maxStreak
        if let d = p.lastDailyDate { lastDailyDate = d }
        if let d = p.hintFreeDay, d == Self.localDay() {
            if hintFreeDay != d { hintFreeDay = d; hintFreeUsed = 0 }
            hintFreeUsed = max(hintFreeUsed, p.hintFreeUsed)
        }
    }

    /// The first tier-3 explanation is a gift (design/02 §3: "lần đầu ở L22"); later ones need Plus (or an ad, later).
    func takeTier3Intro() -> Bool {
        guard !defaults.bool(forKey: "hints.tier3Intro") else { return false }
        defaults.set(true, forKey: "hints.tier3Intro")
        return true
    }

    // MARK: Daily (design/06)

    /// The server decides the streak (freeze included); until it has acked `date`, show what it will most likely say.
    func streak(after date: String) -> Int {
        if lastDailyDate == date { return currentStreak }
        if let last = lastDailyDate, last == Self.dayBefore(date) { return currentStreak + 1 }
        return 1
    }

    private static func dayBefore(_ date: String) -> String? {
        let f = DateFormatter()
        f.calendar = Calendar(identifier: .gregorian)
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "UTC")
        f.dateFormat = "yyyy-MM-dd"
        guard let d = f.date(from: date) else { return nil }
        return f.string(from: d.addingTimeInterval(-86_400))
    }

    func queueDaily(_ r: Wire.DailyResult) {
        guard !pendingDaily.contains(where: { $0.puzzleDate == r.puzzleDate }) else { return }
        pendingDaily.append(r)
        Task { await sync() }
    }

    func dailyPuzzle(_ date: String) async throws -> Wire.DailyPuzzle {
        try await api.get("v1/daily/\(date)", query: ["tz_offset_min": String(TimeZone.current.secondsFromGMT() / 60)])
    }

    func dailyStats(_ date: String) async -> Wire.DailyStats? {
        try? await api.get("v1/daily/\(date)/stats", query: ["tz_offset_min": String(TimeZone.current.secondsFromGMT() / 60)])
    }

    /// Local calendar day, "2026-11-29": a new Daily at 00:00 on the player's clock (design/06 §1).
    static func localDay(_ date: Date = Date()) -> String {
        let c = Calendar(identifier: .gregorian).dateComponents(in: .current, from: date)
        return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
    }

    // MARK: Themes

    /// Classic, the server's `building_theme`s, and any theme gift for a level solved here but not yet synced
    /// (the server grants the same one on the next sync).
    var ownedThemes: [BuildingTheme] {
        var ids: Set<String> = ["classic"]
        for c in cosmetics where c.type == "building_theme" { ids.insert(c.id) }
        for id in store?.completed ?? [] {
            if let t = BuildingTheme.reward(id, config: config["levels.rewards"]) { ids.insert(t.id) }
        }
        return BuildingTheme.all.filter { ids.contains($0.id) }
    }

    var theme: BuildingTheme {
        let owned = ownedThemes
        let pick = equippedTheme ?? cosmetics.first { $0.type == "building_theme" && $0.isEquipped }?.id
        // No choice made yet: wear the newest theme earned (design/09 §3), so the L50 gift shows at once.
        return owned.first { $0.id == pick } ?? owned.last ?? .classic
    }

    // MARK: Sign in with Apple

    /// Raw Apple nonce and when it stops being accepted (a minute early, for clock drift and the Apple sheet).
    private var appleNonce: (raw: String, until: Date)?

    /// Fetched before the Apple sheet opens: the button's request closure cannot wait for the network.
    func prepareAppleNonce() async {
        if let n = appleNonce, n.until > Date() { return }
        guard let n = try? await api.appleNonce() else { return }
        appleNonce = (n.nonce, Date().addingTimeInterval(Double(max(0, n.expiresIn - 60))))
    }

    /// What goes in `ASAuthorizationAppleIDRequest.nonce`: lowercase hex SHA-256 of the raw nonce. Nil when expired.
    var appleNonceHash: String? {
        guard let n = appleNonce, n.until > Date() else { return nil }
        return SHA256.hash(data: Data(n.raw.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    /// Links this account to the Apple ID. If the Apple ID already has an account (another phone), the server moves
    /// this device to it and merges what was played here; progress only goes up and items add, so nothing is lost.
    /// The nonce is used up by any attempt, so the next tap gets a new one.
    func linkApple(identityToken: String, authorizationCode: String?) async throws {
        guard let nonce = appleNonce?.raw else { throw APIError.offline }
        appleNonce = nil
        defer { Task { await prepareAppleNonce() } }
        await sync() // items used or won here go to this account first; the merge job carries them over
        let r = try await api.linkApple(.init(identityToken: identityToken, authorizationCode: authorizationCode, nonce: nonce))
        appleLinked = true
        Analytics.log("apple_link", ["highest_level": store?.highestCompleted ?? 0, "merged": r.merged ? 1 : 0])
        await refresh()
        if r.merged { await sync() } // local progress up to the merged account
    }

    // MARK: Account (design/08)

    /// GET /v1/account/export, saved as a JSON file for the share sheet.
    func exportData() async throws -> URL {
        let data = try await api.raw("GET", "v1/account/export")
        let pretty = (try? JSONSerialization.jsonObject(with: data))
            .flatMap { try? JSONSerialization.data(withJSONObject: $0, options: [.prettyPrinted, .sortedKeys]) } ?? data
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("good-neighbors-data.json")
        try pretty.write(to: url, options: .atomic)
        return url
    }

    /// DELETE /v1/account (202 pending_deletion), then wipe this device so the next launch is a new player.
    func deleteAccount() async throws {
        _ = try await api.raw("DELETE", "v1/account")
        await api.reset()
        wallets = [:]
        pendingOps = []
        lastReward = nil
        defaults.removeObject(forKey: "inventory.rewarded")
        entitlements = []
        cosmetics = []
        equippedTheme = nil
        appleLinked = false
        pendingDaily = []
        currentStreak = 0
        maxStreak = 0
        lastDailyDate = nil
        hintFreeDay = nil
        hintFreeUsed = 0
        for k in ["daily.results", "daily.puzzle", "daily.board", "push.softAskedAt", "hints.tier3Intro"] { defaults.removeObject(forKey: k) }
        config = [:]
        for k in ["config.values", "config.etag"] { defaults.removeObject(forKey: k) }
        store?.reset()
        daily?.reset()
    }
}

/// The four `item_type`s (db/db-design.md §9).
enum Item: String, CaseIterable, Identifiable {
    case hint, checkMistakes = "check_mistakes", smartPencil = "smart_pencil", skipLevel = "skip_level"
    var id: String { rawValue }
    var name: String {
        switch self {
        case .hint: return "Hint"
        case .checkMistakes: return "Mistake Check"
        case .smartPencil: return "Smart Pencil"
        case .skipLevel: return "Skip"
        }
    }
    var plural: String { self == .checkMistakes ? "Mistake Checks" : name + "s" }
    var symbol: String {
        switch self {
        case .hint: return "lightbulb.fill"
        case .checkMistakes: return "checkmark.circle"
        case .smartPencil: return "pencil.and.scribble"
        case .skipLevel: return "forward.end.fill"
        }
    }
}

struct LevelReward: Equatable {
    let level: String
    let item: Item
    let qty: Int
    var text: String { "+\(qty) \(qty == 1 ? item.name : item.plural)" }

    /// Same shape and defaults as the backend's `LevelRewardConfig` (syncsvc/rewards.go).
    static func lookup(_ level: String, config: JSONValue?) -> LevelReward? {
        guard let n = LevelStore.number(level) else { return nil }
        let byLevel = config?["byLevel"]
        let entry: (String, Int)?
        if let e = byLevel?[level] {
            entry = e["item"]?.string.flatMap { i in e["qty"]?.int.map { (i, $0) } }
        } else if byLevel == nil {
            entry = ["L15": ("hint", 3), "L30": ("check_mistakes", 2), "L40": ("smart_pencil", 2)][level]
        } else {
            entry = nil
        }
        if let (i, q) = entry, q > 0, let item = Item(rawValue: i) { return LevelReward(level: level, item: item, qty: q) }
        let special = config?["streetSpecialHintQty"]?.int ?? 1
        if special > 0 && n % 10 == 9 { return LevelReward(level: level, item: .hint, qty: special) }
        return nil
    }
}

enum PaywallTrigger: String, Identifiable {
    case level50 = "L50_complete"
    case settings
    var id: String { rawValue }
}
