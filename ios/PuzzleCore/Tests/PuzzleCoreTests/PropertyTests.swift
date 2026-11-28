import Foundation
import XCTest
import PuzzleCore

/// design/05 §6. PUZZLE_PROPERTY_N=10000 for the full run (use -c release).
final class PropertyTests: XCTestCase {
    static let n = Int(ProcessInfo.processInfo.environment["PUZZLE_PROPERTY_N"] ?? "") ?? 60

    static let configs: [GeneratorConfig] = [
        GeneratorConfig(id: "p23", rows: 2, cols: 3, residents: ["boris", "dex", "june", "mabel", "nora", "priya"], givens: 1,
                        ruleTypes: [.ADJ, .NOT_ADJ, .FLOOR, .END, .DIRECT_ABOVE], tmax: .t2),
        GeneratorConfig(id: "p33", rows: 3, cols: 3, residents: ["a", "b", "c", "d", "e", "f", "g", "h", "i"], givens: 1,
                        ruleTypes: [.ADJ, .NOT_ADJ, .FLOOR, .DIRECT_ABOVE, .SAME_FLOOR, .DIFF_FLOOR, .HIGHER, .LOWER], tmax: .t4),
        GeneratorConfig(id: "p34", rows: 3, cols: 4, residents: ["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"],
                        attrs: ["a": ["cat"], "c": ["cat"], "e": ["musician"], "h": ["musician"], "k": ["cat"]], givens: 1,
                        ruleTypes: [.ADJ, .NOT_ADJ, .FLOOR, .END, .HIGHER, .DIRECT_ABOVE, .ATTR_ADJ, .ATTR_NOT_ADJ, .ATTR_SAME_FLOOR], tmax: .t4),
        GeneratorConfig(id: "pE", rows: 2, cols: 4, residents: ["a", "b", "c", "d", "e", "f", "g"], givens: 1,
                        ruleTypes: [.ADJ, .NOT_ADJ, .FLOOR, .EMPTY, .SAME_FLOOR, .DIRECT_ABOVE], tmax: .t4),
    ]

    func testProperties() throws {
        var made = 0
        var seed: UInt64 = 1
        var attempts = 0
        while made < Self.n && attempts < Self.n * 20 {
            attempts += 1
            let c = Self.configs[Int(seed % UInt64(Self.configs.count))]
            defer { seed += 1 }
            guard let level = Generator.generate(c, seed: seed) else { continue }
            made += 1
            let p = try Puzzle(level)

            // 1. exactly one solution
            let bt = Backtracker(p).count(limit: 2)
            XCTAssertEqual(bt.count, 1, "\(level.id) seed \(seed)")
            // 2. human solver finishes without backtracking
            let r = Solver(p).solve()
            XCTAssertEqual(r.outcome, .solved, "seed \(seed)")
            XCTAssertEqual(r.solution, bt.first)
            XCTAssertLessThanOrEqual(r.tmax, c.tmax)
            // 3. deterministic
            XCTAssertEqual(Generator.generate(c, seed: seed), level)
            XCTAssertEqual(Solver(p).solve().steps, r.steps)

            let h = try XCTUnwrap(HintEngine(puzzle: p))
            let solution = h.solution
            var rng = SplitMix64(seed: seed)
            for _ in 0..<5 {
                // 4. every correct intermediate board: tier 2 matches the solution
                var board: [Int: Int] = [:]
                for r in 0..<solution.count where p.givens[r] == nil && rng.int(below: 2) == 0 { board[r] = solution[r] }
                switch h.hint(board: board) {
                case .next(let seg):
                    XCTAssertEqual(seg.placement.unit, solution[seg.placement.resident], "seed \(seed)")
                    XCTAssertNil(board[seg.placement.resident])
                    XCTAssertFalse(HintText.sentences(seg.steps, puzzle: p).contains { HintText.english($0).isEmpty })
                case .solved:
                    XCTAssertEqual(board.count + p.givens.count, solution.count)
                case .inconsistent:
                    XCTFail("correct board reported inconsistent, seed \(seed)")
                }
                // 5. one wrong placement: tier 2 never offers a move
                let movable = (0..<solution.count).filter { p.givens[$0] == nil }
                guard let r = movable.isEmpty ? nil : movable[rng.int(below: movable.count)] else { continue }
                var taken = Set(p.givens.values)
                for (k, v) in board where k != r { taken.insert(v) }
                let wrong = (0..<p.grid.count).filter { $0 != solution[r] && !taken.contains($0) }
                guard !wrong.isEmpty else { continue }
                board[r] = wrong[rng.int(below: wrong.count)]
                if case .next = h.hint(board: board) { XCTFail("move offered on a wrong board, seed \(seed)") }
            }
        }
        XCTAssertGreaterThanOrEqual(made, Self.n / 2, "generator succeeds too rarely")
    }
}
