import Foundation
import PuzzleCore

/// Bundled curated pack plus local progress. Works offline from the first launch (design/03 §1).
@MainActor
final class LevelStore: ObservableObject {
    let levels: [Level]
    @Published private(set) var completed: Set<String>
    private let defaults: UserDefaults
    /// Backend hook: sync after each solved level.
    /// Backend hook: (level id, first time solved on this device).
    var didComplete: ((String, Bool) -> Void)?

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        levels = LevelStore.loadBundled()
        completed = Set(defaults.stringArray(forKey: "completed") ?? [])
    }

    static func loadBundled() -> [Level] {
        guard let url = Bundle.main.url(forResource: "curated-001", withExtension: "json"),
              let data = try? Data(contentsOf: url),
              let pack = try? JSONDecoder().decode(LevelPack.self, from: data) else { return [] }
        return pack.levels
    }

    func isUnlocked(_ index: Int) -> Bool {
        index == 0 || completed.contains(levels[index - 1].id)
    }

    func markCompleted(_ id: String) {
        let fresh = completed.insert(id).inserted
        defaults.set(Array(completed).sorted(), forKey: "completed")
        defaults.removeObject(forKey: "board." + id)
        defaults.removeObject(forKey: "marks." + id)
        didComplete?(id, fresh)
    }

    /// Highest level number solved (levels unlock in order, so this is the player's progress).
    var highestCompleted: Int { completed.compactMap(LevelStore.number).max() ?? 0 }

    nonisolated static func number(_ id: String) -> Int? { Int(id.dropFirst()) }

    /// Progress from the server (another device, or a reinstall): mark everything up to it solved. Never goes down.
    func restore(upTo highest: Int) {
        guard highest > highestCompleted else { return }
        for l in levels { if let n = LevelStore.number(l.id), n <= highest { completed.insert(l.id) } }
        defaults.set(Array(completed).sorted(), forKey: "completed")
    }

    /// After account deletion.
    func reset() {
        for l in levels { for k in ["board.", "marks."] { defaults.removeObject(forKey: k + l.id) } }
        completed = []
        defaults.removeObject(forKey: "completed")
    }

    /// Placements saved after every move, so leaving mid-level loses nothing (design/03 §3).
    func savedBoard(_ id: String) -> [Int: Int] {
        guard let raw = defaults.dictionary(forKey: "board." + id) as? [String: Int] else { return [:] }
        var out: [Int: Int] = [:]
        for (k, v) in raw {
            if let r = Int(k) { out[r] = v }
        }
        return out
    }

    /// Crosses on the building: "n" = the player's notes, "p" = smart_pencil results (paid for, so kept too).
    /// resident → bit mask of units.
    func savedMarks(_ id: String) -> GameModel.Marks {
        let raw = defaults.dictionary(forKey: "marks." + id) as? [String: [String: Int]] ?? [:]
        func decode(_ d: [String: Int]?) -> [Int: UInt64] {
            var out: [Int: UInt64] = [:]
            for (k, v) in d ?? [:] { if let r = Int(k), v > 0 { out[r] = UInt64(v) } }
            return out
        }
        return GameModel.Marks(notes: decode(raw["n"]), pencil: decode(raw["p"]))
    }

    func saveMarks(_ id: String, _ m: GameModel.Marks) {
        func encode(_ d: [Int: UInt64]) -> [String: Int] {
            var out: [String: Int] = [:]
            for (k, v) in d where v != 0 { out[String(k)] = Int(v) }
            return out
        }
        defaults.set(["n": encode(m.notes), "p": encode(m.pencil)], forKey: "marks." + id)
    }

    func saveBoard(_ id: String, _ board: [Int: Int]) {
        var raw: [String: Int] = [:]
        for (k, v) in board { raw[String(k)] = v }
        defaults.set(raw, forKey: "board." + id)
    }
}
