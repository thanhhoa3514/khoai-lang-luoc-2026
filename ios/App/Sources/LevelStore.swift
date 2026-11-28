import Foundation
import PuzzleCore

/// Bundled curated pack plus local progress. Works offline from the first launch (design/03 §1).
@MainActor
final class LevelStore: ObservableObject {
    let levels: [Level]
    @Published private(set) var completed: Set<String>
    private let defaults: UserDefaults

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
        completed.insert(id)
        defaults.set(Array(completed).sorted(), forKey: "completed")
        defaults.removeObject(forKey: "board." + id)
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

    func saveBoard(_ id: String, _ board: [Int: Int]) {
        var raw: [String: Int] = [:]
        for (k, v) in board { raw[String(k)] = v }
        defaults.set(raw, forKey: "board." + id)
    }
}
