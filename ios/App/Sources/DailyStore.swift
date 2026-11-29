import Foundation
import PuzzleCore

/// Today's Daily (design/06). Kept apart from LevelStore on purpose: a Daily must never touch campaign progress,
/// level gifts or `highestLevel` (its id is "daily-2026-11-29", not "L…").
@MainActor
final class DailyStore: ObservableObject {
    /// What the player saw when they solved it; also the share card.
    struct Result: Codable, Equatable, Identifiable {
        let date: String
        let solveMs: Int
        let hints: Int
        let mistakes: Int
        /// Share rows, top floor first: 🟩 right first time, 🟧 moved before right, 🟨 placed by a tier-2 hint, ⬜ empty or given.
        let rows: [String]
        var id: String { date }
    }

    enum State: Equatable {
        case idle, loading
        case ready(Level)
        /// 404: the server has no puzzle for this day.
        case unavailable
        case failed
    }

    private struct SavedBoard: Codable {
        var date: String
        var board: [Int: Int]
        var elapsedMs: Int
    }

    @Published private(set) var state: State = .idle
    @Published private(set) var results: [String: Result] { didSet { save(results, "daily.results") } }
    private var loadedDate: String?
    private let defaults: UserDefaults
    /// UI tests: this bundled level is served as today's Daily (no network).
    var fixture: Level?

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        results = (try? JSONDecoder().decode([String: Result].self, from: defaults.data(forKey: "daily.results") ?? Data())) ?? [:]
    }

    var today: String { Backend.localDay() }
    var todayResult: Result? { results[today] }

    /// Today's puzzle: fixture, then the cached copy for today, then the server.
    func load(_ backend: Backend) async {
        let date = today
        if loadedDate == date, case .ready = state { return }
        if let f = fixture {
            var l = f
            l.id = "daily-\(date)"
            finishLoad(l, date)
            return
        }
        if let data = defaults.data(forKey: "daily.puzzle"), let p = try? JSONDecoder().decode(Wire.DailyPuzzle.self, from: data),
           p.date == date, let l = Self.level(p) {
            finishLoad(l, date)
            return
        }
        state = .loading
        do {
            let p = try await backend.dailyPuzzle(date)
            if let l = Self.level(p) {
                defaults.set(try? JSONEncoder().encode(p), forKey: "daily.puzzle")
                finishLoad(l, date)
            } else {
                state = .failed
            }
        } catch APIError.server(status: 404, code: _, body: _) {
            state = .unavailable
        } catch {
            state = .failed
        }
    }

    private func finishLoad(_ l: Level, _ date: String) {
        loadedDate = date
        state = .ready(l)
    }

    /// The server's `puzzle` is PuzzleCore level JSON (as an object or a JSON string). The id is always ours, and the
    /// grid comes from gridRows/gridCols when missing. Anything GameModel could not play is "not available".
    static func level(_ p: Wire.DailyPuzzle) -> Level? {
        var value = p.puzzle
        if case .string(let s) = value, let v = try? JSONDecoder().decode(JSONValue.self, from: Data(s.utf8)) { value = v }
        guard case .object(var o) = value else { return nil }
        o["id"] = .string("daily-\(p.date)")
        // JSONValue keeps numbers as Double: a 64-bit seed would not survive the trip, and the app never reads it.
        o["seed"] = nil
        if o["grid"] == nil { o["grid"] = .array([.number(Double(p.gridRows)), .number(Double(p.gridCols))]) }
        guard let data = try? JSONEncoder().encode(JSONValue.object(o)),
              let level = try? JSONDecoder().decode(Level.self, from: data),
              let puzzle = try? Puzzle(level), HintEngine(puzzle: puzzle) != nil else { return nil }
        return level
    }

    // MARK: board in progress (one day at a time)

    func savedBoard(_ date: String) -> [Int: Int] { saved(date)?.board ?? [:] }
    func elapsedMs(_ date: String) -> Int { saved(date)?.elapsedMs ?? 0 }

    func saveBoard(_ date: String, _ board: [Int: Int]) {
        save(SavedBoard(date: date, board: board, elapsedMs: elapsedMs(date)), "daily.board")
    }

    func saveElapsed(_ date: String, _ ms: Int) {
        save(SavedBoard(date: date, board: savedBoard(date), elapsedMs: ms), "daily.board")
    }

    private func saved(_ date: String) -> SavedBoard? {
        guard let d = defaults.data(forKey: "daily.board"), let b = try? JSONDecoder().decode(SavedBoard.self, from: d),
              b.date == date else { return nil }
        return b
    }

    /// Solved: the puzzle locks and only the result is shown from now on (design/06 §1).
    func finish(_ r: Result) {
        var all = results
        all[r.date] = r
        // Enough for a future calendar; older days live on the server.
        for k in all.keys.sorted().dropLast(62) { all[k] = nil }
        results = all
        defaults.removeObject(forKey: "daily.board")
    }

    /// UI tests only.
    func seed(_ r: Result) { results[r.date] = r }

    func reset() {
        results = [:]
        state = .idle
        loadedDate = nil
        for k in ["daily.board", "daily.puzzle"] { defaults.removeObject(forKey: k) }
    }

    // MARK: numbering and sharing (design/06 §1, §4)

    /// "#N": days since `daily.epoch_date` + 1. Nil before launch day, then the card shows the date.
    static func number(_ date: String, config: [String: JSONValue]) -> Int? {
        guard let epoch = config["daily.epoch_date"]?.string, let a = day(epoch), let b = day(date) else { return nil }
        let n = (Calendar(identifier: .gregorian).dateComponents([.day], from: a, to: b).day ?? -1) + 1
        return n >= 1 ? n : nil
    }

    private static func day(_ s: String) -> Date? {
        let f = DateFormatter()
        f.calendar = Calendar(identifier: .gregorian)
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "UTC")
        f.dateFormat = "yyyy-MM-dd"
        return f.date(from: s)
    }

    static func title(_ date: String, number: Int?) -> String { number.map { "#\($0)" } ?? date }

    /// No names and no answers: only colors (design/06 §4). The App Store link is added once the app id exists.
    static func shareText(_ r: Result, number: Int?, streak: Int) -> String {
        var lines = ["Good Neighbors \(title(r.date, number: number)) 🏠", "⏱ \(clock(r.solveMs))  💡 \(r.hints)"]
        lines += r.rows
        if streak > 0 { lines.append("🔥 \(streak)") }
        return lines.joined(separator: "\n")
    }

    static func clock(_ ms: Int) -> String {
        let s = max(0, ms) / 1000
        return s >= 3600 ? String(format: "%d:%02d:%02d", s / 3600, s / 60 % 60, s % 60) : String(format: "%d:%02d", s / 60, s % 60)
    }

    private func save<T: Encodable>(_ v: T, _ key: String) { defaults.set(try? JSONEncoder().encode(v), forKey: key) }
}
