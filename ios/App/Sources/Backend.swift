import Foundation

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
    /// Set when a paywall trigger fires; RootView presents it (design/02 §6: max 1 per session).
    @Published var paywall: PaywallTrigger?
    private var paywallShownThisSession = false

    private let api = APIClient.shared
    private let defaults: UserDefaults
    private weak var store: LevelStore?
    private var syncing = false
    private var syncAgain = false

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        wallets = Self.load(defaults, "inventory.wallets") ?? [:]
        pendingOps = Self.load(defaults, "inventory.pending") ?? []
        cosmetics = Self.load(defaults, "cosmetics") ?? []
        equippedTheme = defaults.string(forKey: "theme.equipped")
        appleLinked = defaults.bool(forKey: "account.apple")
        config = (defaults.data(forKey: "config.values")).flatMap { try? JSONDecoder().decode([String: JSONValue].self, from: $0) } ?? [:]
    }

    var hasPlusOnServer: Bool {
        entitlements.contains { $0.key == "plus" && ($0.expiresAt.map { $0 > Date() } ?? true) }
    }

    /// Paywall stays hidden until Plus unlocks something real (ads, Daily archive, tier-1 cap). Remote config
    /// `paywall.plus` = {"enabled": true} turns it on.
    var paywallEnabled: Bool { config["paywall.plus"]?["enabled"]?.bool ?? false }

    func attach(_ store: LevelStore) {
        self.store = store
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
            if b.config.unchanged != true, let values = b.config.values {
                config = values
                defaults.set(try? JSONEncoder().encode(values), forKey: "config.values")
                defaults.set(b.config.etag, forKey: "config.etag")
            }
            store?.restore(upTo: b.progress.highestLevel)
            if !pendingOps.isEmpty { await sync() }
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
            let req = Wire.SyncRequest(requestId: UUID().uuidString, tzOffsetMin: TimeZone.current.secondsFromGMT() / 60,
                                       inventoryOps: ops.isEmpty ? nil : ops,
                                       progress: .init(highestLevel: store.highestCompleted, levelsCompleted: store.completed.count))
            do {
                let r: Wire.SyncResponse = try await api.post("v1/sync", req)
                online = true
                // Response wallets already include `ops`; replays are no-ops on the server.
                pendingOps.removeAll { ops.contains($0) }
                wallets = r.wallets
                store.restore(upTo: r.progress.highestLevel)
                if !pendingOps.isEmpty { syncAgain = true }
            } catch APIError.server(status: 400, code: "invalid_request", body: _) where !ops.isEmpty {
                // A rejected batch must not block every later sync. Gifts are the likely cause (remote config changed
                // `levels.rewards`): drop those first and keep the player's spends; drop spends only if they alone fail.
                let gifts = ops.filter { $0.reason == "reward" }
                pendingOps.removeAll { (gifts.isEmpty ? ops : gifts).contains($0) }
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
    @discardableResult
    func use(_ item: Item, level: String) -> Bool {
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

    /// Links this account to the Apple ID. If the Apple ID already has an account (another phone), the server moves
    /// this device to it and merges what was played here; progress only goes up and items add, so nothing is lost.
    func linkApple(identityToken: String, authorizationCode: String?) async throws {
        await sync() // items used or won here go to this account first; the merge job carries them over
        let r = try await api.linkApple(.init(identityToken: identityToken, authorizationCode: authorizationCode))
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
        config = [:]
        for k in ["config.values", "config.etag"] { defaults.removeObject(forKey: k) }
        store?.reset()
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
