/// Hints from the player's current board (design/05 §3–4). Pencil notes are never an input.
public struct HintEngine: Sendable {
    public let puzzle: Puzzle
    public let solution: [Int]
    let solver: Solver

    public enum Result: Hashable, Sendable {
        case solved
        /// Someone is in the wrong unit. `rule` is a visibly broken rule to light up for tier 1, if any.
        /// Tier 2 must not charge in this case.
        case inconsistent(rule: Int?)
        case next(Segment)
    }

    public struct Segment: Hashable, Sendable {
        /// Steps up to and including the next placement.
        public var steps: [Step]
        /// Tier 2: light up this resident and unit.
        public var placement: Placement
        /// Tier 1: rule (nil for T2/locked-pair steps) and residents of the first step.
        public var tier1Rule: Int?
        public var tier1Residents: [Int]
    }

    /// Solves the level once at open. Returns nil if it has no solution.
    public init?(puzzle: Puzzle) {
        let solver = Solver(puzzle)
        let r = solver.solve()
        if let sol = r.solution {
            solution = sol
        } else if let sol = Backtracker(puzzle).count(limit: 1).first {
            solution = sol
        } else {
            return nil
        }
        self.puzzle = puzzle
        self.solver = solver
    }

    /// `board`: player placements, resident index → unit index (givens are added automatically).
    public func mistakes(board: [Int: Int]) -> [Int] {
        board.keys.sorted().filter { puzzle.givens[$0] == nil && board[$0] != solution[$0] }
    }

    public func hint(board: [Int: Int]) -> Result {
        guard let s = puzzle.state(placements: board) else { return .inconsistent(rule: nil) }
        if !mistakes(board: board).isEmpty {
            var broken: Int?
            if case .ruleBroken(let i) = solver.contradiction(s) { broken = i }
            return .inconsistent(rule: broken)
        }
        if s.allPlaced { return .solved }
        let r = solver.solve(from: s, untilPlacement: true)
        if let p = r.steps.last?.placements.first, r.outcome == .paused || r.outcome == .solved {
            let first = r.steps[0]
            return .next(Segment(steps: r.steps, placement: p, tier1Rule: first.rule, tier1Residents: first.residents))
        }
        // The player's order can leave the human solver stuck; still give a correct move.
        let r0 = s.unplaced[0]
        let p = Placement(resident: r0, unit: solution[r0])
        return .next(Segment(steps: [], placement: p, tier1Rule: nil, tier1Residents: [r0]))
    }

    /// smart_pencil: units ruled out for `resident` by T1 and T2 only (design/05 §4).
    public func smartPencil(board: [Int: Int], resident: Int) -> UInt64 {
        guard let s = puzzle.state(placements: board), !s.isPlaced(resident) else { return 0 }
        let r = solver.solve(from: s, maxTechnique: .t2)
        let left = r.state.isPlaced(resident) ? bit(r.state.placed[resident]) : r.state.cand[resident]
        return puzzle.grid.all & ~s.occupied & ~left
    }
}
