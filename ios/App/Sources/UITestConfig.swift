import Foundation
import PuzzleCore

/// Launch arguments for the screenshot UI tests (ios/UITests). Debug builds only; Release always gets nil.
/// -uiTest                 fresh, isolated UserDefaults; no network, no StoreKit, no analytics
/// -uiCompleted N          levels L1…LN solved
/// -uiLevel N              open LN at launch
/// -uiAlmostSolved         LN's board holds the solution minus one resident
/// -uiWallet a:2,b:1       item balances
/// -uiDark                 dark appearance (text size: -UIPreferredContentSizeCategoryName)
/// -uiPaywall              present the Plus paywall
/// -uiDaily N              LN is today's Daily (with -uiAlmostSolved: its board minus one resident)
/// -uiDailyDone            today's Daily is already solved (result screen)
struct UITestConfig {
    let completed: Int
    let level: Int?
    let almostSolved: Bool
    let wallet: [String: Int]
    let dark: Bool
    let paywall: Bool
    let daily: Int?
    let dailyDone: Bool
    let defaults: UserDefaults

    static let current: UITestConfig? = {
        #if DEBUG
        let a = ProcessInfo.processInfo.arguments
        guard a.contains("-uiTest") else { return nil }
        func value(_ k: String) -> String? { a.firstIndex(of: k).flatMap { $0 + 1 < a.count ? a[$0 + 1] : nil } }
        let d = UserDefaults(suiteName: "uitest")!
        d.removePersistentDomain(forName: "uitest")
        var wallet: [String: Int] = [:]
        for pair in (value("-uiWallet") ?? "").split(separator: ",") {
            let kv = pair.split(separator: ":")
            if kv.count == 2, let n = Int(kv[1]) { wallet[String(kv[0])] = n }
        }
        return UITestConfig(completed: value("-uiCompleted").flatMap(Int.init) ?? 0, level: value("-uiLevel").flatMap(Int.init),
                            almostSolved: a.contains("-uiAlmostSolved"), wallet: wallet, dark: a.contains("-uiDark"),
                            paywall: a.contains("-uiPaywall"), daily: value("-uiDaily").flatMap(Int.init),
                            dailyDone: a.contains("-uiDailyDone"), defaults: d)
        #else
        return nil
        #endif
    }()

    @MainActor
    func apply(store: LevelStore, backend: Backend, daily dailyStore: DailyStore) {
        store.restore(upTo: completed)
        backend.seedForUITest(wallets: wallet)
        func almost(_ l: Level) -> [Int: Int]? {
            guard let p = try? Puzzle(l), let engine = HintEngine(puzzle: p) else { return nil }
            var board: [Int: Int] = [:]
            for r in 0..<p.residentIDs.count where p.givens[r] == nil { board[r] = engine.solution[r] }
            if let last = board.keys.max() { board[last] = nil }
            return board
        }
        if let n = level, almostSolved, n >= 1, n <= store.levels.count, let b = almost(store.levels[n - 1]) {
            store.saveBoard(store.levels[n - 1].id, b)
        }
        if let n = daily, n >= 1, n <= store.levels.count {
            let l = store.levels[n - 1]
            dailyStore.fixture = l
            if almostSolved, let b = almost(l) { dailyStore.saveBoard(dailyStore.today, b) }
            if dailyDone {
                dailyStore.seed(.init(date: dailyStore.today, solveMs: 161_000, hints: 1, mistakes: 1,
                                 rows: ["🟩🟧🟩", "🟩🟨⬜", "🟩🟩🟩"]))
            }
        }
        if paywall { backend.paywall = .settings }
    }
}
