/// Checks a level the way the build and the game rely on it (design/05 §2 rule 2).
public enum Validation {
    public struct Report: Hashable, Sendable {
        public var levelID: String
        public var problems: [String]
        public var difficulty: Difficulty?
        public var ok: Bool { problems.isEmpty }
    }

    public static func check(_ level: Level, maxTechnique: Technique = .t4) -> Report {
        var problems: [String] = []
        let puzzle: Puzzle
        do { puzzle = try Puzzle(level) } catch {
            return Report(levelID: level.id, problems: ["invalid: \(error)"], difficulty: nil)
        }
        let count = Backtracker(puzzle).count(limit: 2).count
        if count != 1 { problems.append("solutions: \(count == 0 ? "0" : "≥2")") }
        let r = Solver(puzzle).solve(maxTechnique: maxTechnique)
        var d: Difficulty?
        if let sol = r.solution {
            d = Difficulty(steps: r.steps, grid: puzzle.grid)
            let hash = puzzle.solutionHash(sol)
            if let h = level.solutionHash, h != hash { problems.append("solution_hash mismatch") }
            if level.solutionHash == nil { problems.append("missing solution_hash") }
            if let stored = level.difficulty, stored != d { problems.append("difficulty mismatch: stored \(stored.score), now \(d!.score)") }
        } else {
            problems.append("solver \(maxTechnique.name) does not finish (\(r.outcome))")
        }
        return Report(levelID: level.id, problems: problems, difficulty: d)
    }
}
