/// Exhaustive check used by tests and pzcli (design/05 §2 rule 2). Never needed in the game itself.
public struct Backtracker: Sendable {
    public let puzzle: Puzzle
    public init(_ puzzle: Puzzle) { self.puzzle = puzzle }

    public struct Result: Sendable {
        public var count: Int
        public var first: [Int]?
    }

    /// Counts solutions, stopping at `limit`.
    public func count(limit: Int = 2) -> Result {
        var result = Result(count: 0, first: nil)
        let solver = Solver(puzzle)
        guard let start = puzzle.state() else { return result }
        func dfs(_ s: BoardState) {
            let r = solver.solve(from: s, maxTechnique: .t3)
            switch r.outcome {
            case .contradiction: return
            case .solved:
                result.count += 1
                if result.first == nil { result.first = r.state.placed }
            case .stuck, .paused:
                let open = r.state.unplaced
                guard let pick = open.min(by: { r.state.cand[$0].bitCount < r.state.cand[$1].bitCount }) else { return }
                for u in r.state.cand[pick].bitIndices {
                    var n = r.state
                    n.place(pick, u)
                    dfs(n)
                    if result.count >= limit { return }
                }
            }
        }
        dfs(start)
        return result
    }
}
