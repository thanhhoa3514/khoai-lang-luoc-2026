import Foundation
import PuzzleCore

/// One level in play. Board = player placements (resident index → unit index); givens live in the puzzle.
@MainActor
final class GameModel: ObservableObject {
    struct HintDisplay: Equatable {
        var tier: Int
        var rule: Int?
        var residents: Set<Int>
        var unit: Int?
        var text: [String]
    }

    let level: Level
    let puzzle: Puzzle
    private let engine: HintEngine?
    private let onChange: ([Int: Int]) -> Void

    @Published private(set) var board: [Int: Int]
    @Published private(set) var history: [[Int: Int]] = []
    @Published var selected: Int?
    @Published private(set) var hint: HintDisplay?
    @Published private(set) var mistakes: Set<Int> = []

    init(level: Level, saved: [Int: Int], onChange: @escaping ([Int: Int]) -> Void) {
        // Bundled levels are checked by BundledPackTests, so this cannot fail in a shipped build.
        guard let p = try? Puzzle(level) else { fatalError("invalid level \(level.id)") }
        self.level = level
        puzzle = p
        engine = HintEngine(puzzle: p)
        self.onChange = onChange
        var b: [Int: Int] = [:]
        var taken = Set(p.givens.values)
        for (r, u) in saved.sorted(by: { $0.key < $1.key })
        where r < p.residentIDs.count && p.givens[r] == nil && u >= 0 && u < p.grid.count && !taken.contains(u) {
            b[r] = u
            taken.insert(u)
        }
        board = b
    }

    var residentCount: Int { puzzle.residentIDs.count }
    var ruleStatus: [RuleStatus] { puzzle.ruleStatus(board: board) }
    var isSolved: Bool { puzzle.isSolved(board: board) }
    var tray: [Int] { (0..<residentCount).filter { unit(of: $0) == nil } }

    func name(_ r: Int) -> String { HintText.displayName(puzzle.residentIDs[r]) }
    func isGiven(_ r: Int) -> Bool { puzzle.givens[r] != nil }
    func unit(of r: Int) -> Int? { puzzle.givens[r] ?? board[r] }

    func occupant(_ u: Int) -> Int? {
        if let g = puzzle.givens.first(where: { $0.value == u }) { return g.key }
        return board.first(where: { $0.value == u })?.key
    }

    // MARK: moves (tap resident then unit, or drag)

    func tapResident(_ r: Int) {
        guard !isGiven(r) else { return }
        selected = selected == r ? nil : r
    }

    func tapUnit(_ u: Int) {
        if let r = selected {
            move(r, to: u)
            selected = nil
        } else if let r = occupant(u), !isGiven(r) {
            selected = r
        }
    }

    /// Moving onto an occupied unit swaps the two residents (the other one goes back to the tray if the mover came from it).
    func move(_ r: Int, to u: Int) {
        guard r < residentCount, !isGiven(r), u >= 0, u < puzzle.grid.count else { return }
        let other = occupant(u)
        if other == r { return }
        if let o = other, isGiven(o) { return }
        var b = board
        if let o = other { b[o] = board[r] }
        b[r] = u
        commit(b)
    }

    func remove(_ r: Int) {
        guard board[r] != nil else { return }
        var b = board
        b[r] = nil
        commit(b)
    }

    func undo() {
        guard let last = history.last else { return }
        history.removeLast()
        board = last
        changed()
    }

    private func commit(_ b: [Int: Int]) {
        history.append(board)
        board = b
        changed()
    }

    private func changed() {
        hint = nil
        mistakes = []
        onChange(board)
    }

    // MARK: helpers (design/05 §3–4)

    /// Each tap goes one tier deeper on the same step: 1 = which rule, 2 = which move, 3 = why, in words.
    func askHint() {
        guard let engine else { return }
        let tier = min((hint?.tier ?? 0) + 1, 3)
        switch engine.hint(board: board) {
        case .solved:
            hint = nil
        case .inconsistent(let rule):
            hint = HintDisplay(tier: 1, rule: rule, residents: [], unit: nil,
                               text: ["Someone is in the wrong unit. Try Check."])
        case .next(let seg):
            var h = HintDisplay(tier: tier, rule: seg.tier1Rule, residents: Set(seg.tier1Residents), unit: nil, text: [])
            if tier >= 2 {
                h.residents = [seg.placement.resident]
                h.unit = seg.placement.unit
            }
            if tier >= 3 {
                h.text = HintText.sentences(seg.steps, puzzle: puzzle).map { HintText.english($0) }
            }
            hint = h
        }
    }

    func checkMistakes() {
        guard let engine else { return }
        mistakes = Set(engine.mistakes(board: board))
    }
}
