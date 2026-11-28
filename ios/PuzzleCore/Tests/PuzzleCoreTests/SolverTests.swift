import XCTest
import PuzzleCore

final class SolverTests: XCTestCase {
    /// 1×3: Dex given at 1-1. Mabel won't live next to Dex; Mabel wants to live next to June.
    let tiny = Level(id: "T1", grid: [1, 3], givens: [Given(resident: "dex", at: [1, 1])],
                     residents: [Resident(id: "dex"), Resident(id: "june"), Resident(id: "mabel")],
                     rules: [Rule(type: .ADJ, subject: "mabel", object: "june"),
                             Rule(type: .NOT_ADJ, subject: "mabel", object: "dex")])

    func testTinyLevelSolvesWithT1() throws {
        let p = try Puzzle(tiny)
        let r = Solver(p).solve()
        XCTAssertEqual(r.outcome, .solved)
        XCTAssertEqual(r.tmax, .t1)
        // dex, june, mabel → 1-1, 1-2, 1-3
        XCTAssertEqual(r.solution, [0, 1, 2])
        XCTAssertEqual(r.steps.count, 2)
        XCTAssertEqual(r.steps[0].rule, 1)
        XCTAssertEqual(Difficulty(steps: r.steps, grid: p.grid).score, 3.5)
        XCTAssertEqual(Backtracker(p).count().count, 1)
    }

    func testRuleStatus() throws {
        let p = try Puzzle(tiny)
        XCTAssertEqual(p.ruleStatus(board: [:]), [.open, .open])
        XCTAssertEqual(p.ruleStatus(board: [2: 1]), [.open, .broken])
        XCTAssertEqual(p.ruleStatus(board: [2: 2, 1: 1]), [.happy, .happy])
        XCTAssertTrue(p.isSolved(board: [2: 2, 1: 1]))
        XCTAssertFalse(p.isSolved(board: [2: 1, 1: 2]))
    }

    func testZeroGivensNeedColumn() throws {
        // Every other rule type is unchanged by a left-right mirror, so 0 givens only works with COLUMN.
        var c = GeneratorConfig(id: "z", rows: 3, cols: 3, residents: ["a", "b", "c", "d", "e", "f", "g", "h", "i"], givens: 0,
                                ruleTypes: [.ADJ, .NOT_ADJ, .FLOOR, .DIRECT_ABOVE, .HIGHER], tmax: .t4)
        XCTAssertNil(Generator.search(c, seed: 1, tries: 20))
        c.ruleTypes.append(.COLUMN)
        c.required = [.COLUMN]
        let l = try XCTUnwrap(Generator.search(c, seed: 1, tries: 50))
        XCTAssertTrue(Validation.check(l).ok)
        XCTAssertEqual(HintText.ruleCard(Rule(type: .COLUMN, subject: "a", column: 2), rows: 3), "I live in the 2nd unit from the left.")
    }

    func testWording() {
        XCTAssertEqual([1, 2, 3, 4, 11, 12, 13, 21, 22, 101, 111].map(HintText.ordinal),
                       ["1st", "2nd", "3rd", "4th", "11th", "12th", "13th", "21st", "22nd", "101st", "111th"])
        XCTAssertEqual(HintText.ruleCard(Rule(type: .ATTR_ADJ, subject: "mabel", attr: "pet"), rows: 3), "I want a pet owner next to me.")
        XCTAssertEqual(HintText.ruleCard(Rule(type: .ATTR_ADJ, subject: "felix", attr: "musician"), rows: 3), "I want a musician next to me.")
        XCTAssertEqual(HintText.ruleCard(Rule(type: .ATTR_NOT_ADJ, subject: "nora", attr: "musician"), rows: 3), "No musicians next to me.")
        XCTAssertEqual(HintText.ruleCard(Rule(type: .ATTR_SAME_FLOOR, subject: "bea", attr: "dog"), rows: 3), "I want another dog owner on my floor.")
        XCTAssertEqual(HintText.ruleSentence(Rule(type: .ATTR_ADJ, subject: "x", attr: "artist"), rows: 3), "X wants an artist next door.")
        XCTAssertEqual(HintText.ruleCard(Rule(type: .COLUMN, subject: "a", column: 1), rows: 3), "I live in the 1st unit from the left.")
    }

    func testRemovingARuleBreaksUniqueness() throws {
        var l = tiny
        l.rules.removeLast()
        XCTAssertEqual(Backtracker(try Puzzle(l)).count().count, 2)
    }

    func testHintsOnTinyLevel() throws {
        let p = try Puzzle(tiny)
        let h = try XCTUnwrap(HintEngine(puzzle: p))
        guard case .next(let seg) = h.hint(board: [:]) else { return XCTFail("expected a hint") }
        XCTAssertEqual(seg.placement, Placement(resident: 2, unit: 2))
        XCTAssertEqual(seg.tier1Rule, 1)
        let text = HintText.sentences(seg.steps, puzzle: p).map { HintText.english($0) }
        XCTAssertEqual(text, ["Mabel won't live next to Dex. Dex is in 1-1, so Mabel can't be in 1-2. That leaves Mabel only 1-3."])

        // June in Mabel's unit is wrong: no move, no charge.
        XCTAssertEqual(h.hint(board: [1: 2]), .inconsistent(rule: nil))
        XCTAssertEqual(h.mistakes(board: [1: 2]), [1])
        // Mabel next to Dex breaks a visible rule: tier 1 lights that rule.
        XCTAssertEqual(h.hint(board: [2: 1]), .inconsistent(rule: 1))
        XCTAssertEqual(h.hint(board: [1: 1, 2: 2]), .solved)
    }

    func testSmartPencilUsesOnlyT1T2() throws {
        let p = try Puzzle(tiny)
        let h = try XCTUnwrap(HintEngine(puzzle: p))
        // June: 1-1 is taken, Mabel ends in 1-3 → June ruled out of 1-3.
        XCTAssertEqual(h.smartPencil(board: [:], resident: 1), bit(2))
    }

    func testEmptyUnitRule() throws {
        // 1×4, one empty unit. Dex at 1-1, Nora next to Dex, June not next to Dex,
        // Nora wants an empty unit next to her → 1-3 stays empty, June takes 1-4.
        let l = Level(id: "E", grid: [1, 4], givens: [Given(resident: "dex", at: [1, 1])],
                      residents: [Resident(id: "dex"), Resident(id: "june"), Resident(id: "nora")],
                      rules: [Rule(type: .NOT_ADJ, subject: "june", object: "dex"),
                              Rule(type: .ADJ, subject: "nora", object: "dex"),
                              Rule(type: .EMPTY, subject: "nora")])
        let p = try Puzzle(l)
        let r = Solver(p).solve()
        XCTAssertEqual(r.outcome, .solved)
        XCTAssertEqual(r.solution, [0, 3, 1])
        XCTAssertEqual(Backtracker(p).count().count, 1)
    }

    func testT4Needed() throws {
        // Found by the generator; the solver must need exactly one supposition level.
        let c = GeneratorConfig(id: "x", rows: 3, cols: 3, residents: ["a", "b", "c", "d", "e", "f", "g", "h", "i"], givens: 1,
                                ruleTypes: [.ADJ, .NOT_ADJ, .DIRECT_ABOVE, .SAME_FLOOR, .DIFF_FLOOR, .HIGHER], tmax: .t4, exactTmax: true)
        guard let l = Generator.search(c, seed: 1, tries: 300) else { return XCTFail("no T4 level") }
        let p = try Puzzle(l)
        XCTAssertEqual(Solver(p).solve(maxTechnique: .t3).outcome, .stuck)
        XCTAssertEqual(Solver(p).solve().tmax, .t4)
    }
}
