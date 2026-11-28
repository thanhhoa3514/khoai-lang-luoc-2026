/// What a rule card shows: from the placements alone, no deduction.
public enum RuleStatus: Hashable, Sendable {
    case open, happy, broken
}

extension Puzzle {
    /// One status per level rule, in JSON order. `board`: player placements (resident index → unit index).
    public func ruleStatus(board: [Int: Int]) -> [RuleStatus] {
        guard let s = state(placements: board) else { return Array(repeating: .open, count: level.rules.count) }
        var out = Array(repeating: RuleStatus.happy, count: level.rules.count)
        for r in rules {
            if r.violated(s, grid: grid) {
                out[r.source] = .broken
            } else if out[r.source] != .broken && !r.satisfied(s, grid: grid) {
                out[r.source] = .open
            }
        }
        return out
    }

    /// Every resident placed and every rule holds. With a unique solution this is the solution.
    public func isSolved(board: [Int: Int]) -> Bool {
        board.count + givens.count == residentIDs.count && ruleStatus(board: board).allSatisfy { $0 == .happy }
    }
}
