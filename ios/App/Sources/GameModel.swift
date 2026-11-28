import Foundation
import PuzzleCore

/// One level in play. Board = player placements (resident index → unit index); givens live in the puzzle.
@MainActor
final class GameModel: ObservableObject {
    struct HintDisplay: Equatable {
        /// Index into `features.hintTiers` reached so far.
        var stage: Int
        var rule: Int?
        var residents: Set<Int>
        var unit: Int?
        var text: [String]
    }

    struct Bubble: Equatable {
        var resident: Int
        var text: String
        var id = UUID()
    }

    struct FeedbackEvent: Equatable {
        var good: Bool
        var n: Int
    }

    let level: Level
    let puzzle: Puzzle
    let features: Features
    private let engine: HintEngine?
    private let onChange: ([Int: Int]) -> Void

    @Published private(set) var board: [Int: Int]
    @Published private(set) var history: [[Int: Int]] = []
    @Published var selected: Int?
    @Published private(set) var hint: HintDisplay?
    @Published private(set) var mistakes: Set<Int> = []
    @Published private(set) var bubble: Bubble?
    @Published private(set) var feedback: FeedbackEvent?
    /// L1 hand: the next move to show.
    @Published private(set) var guide: Placement?
    /// Bumps on every board change; restarts the idle timer.
    @Published private(set) var moveCount = 0
    private(set) var wrongMoves = 0

    init(level: Level, saved: [Int: Int], onChange: @escaping ([Int: Int]) -> Void) {
        // Bundled levels are checked by BundledPackTests, so this cannot fail in a shipped build.
        guard let p = try? Puzzle(level) else { fatalError("invalid level \(level.id)") }
        self.level = level
        puzzle = p
        features = Features(levelID: level.id)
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

    func id(_ r: Int) -> String { puzzle.residentIDs[r] }
    func name(_ r: Int) -> String { HintText.displayName(id(r)) }
    func isGiven(_ r: Int) -> Bool { puzzle.givens[r] != nil }
    func unit(of r: Int) -> Int? { puzzle.givens[r] ?? board[r] }
    /// A resident the player moved onto the building and has selected: tapping the tray sends them back.
    var selectedOnBuilding: Int? { selected.flatMap { board[$0] != nil ? $0 : nil } }

    func occupant(_ u: Int) -> Int? {
        if let g = puzzle.givens.first(where: { $0.value == u }) { return g.key }
        return board.first(where: { $0.value == u })?.key
    }

    func involves(_ rule: Rule, _ r: Int) -> Bool { rule.subject == id(r) || rule.object == id(r) }

    /// Mood comes from the rules the resident says: any broken → upset, all kept → happy.
    func mood(_ r: Int) -> Mood {
        guard unit(of: r) != nil else { return .waiting }
        let status = ruleStatus
        var own = 0, happy = 0
        for (i, rule) in level.rules.enumerated() where rule.subject == id(r) && i < status.count {
            own += 1
            switch status[i] {
            case .broken: return .upset
            case .happy: happy += 1
            case .open: break
            }
        }
        return own > 0 && own == happy ? .happy : .idle
    }

    // MARK: start and end

    func start() {
        if features.guideEveryMove { guideNext() }
        if !isSolved, let r = tray.first(where: { Cast.line(id($0), .waiting) != nil }) { say(r, .waiting) }
    }

    func celebrate() {
        guide = nil
        hint = nil
        if let r = (0..<residentCount).first(where: { Cast.line(id($0), .win) != nil }) { say(r, .win) }
    }

    func clearBubble(_ id: UUID) {
        if bubble?.id == id { bubble = nil }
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

    /// Tapping the tray with a placed resident selected sends them back (no-drag path).
    func returnSelected() {
        guard let r = selectedOnBuilding else { return }
        selected = nil
        remove(r)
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
        let before = upset()
        commit(b)
        react(moved: r, before: before)
    }

    func remove(_ r: Int) {
        guard board[r] != nil else { return }
        var b = board
        b[r] = nil
        commit(b)
        afterMove()
    }

    func undo() {
        guard features.undo, let last = history.last else { return }
        history.removeLast()
        board = last
        changed()
        afterMove()
    }

    private func upset() -> Set<Int> { Set((0..<residentCount).filter { mood($0) == .upset }) }

    /// Someone newly upset speaks their reason (design/04 §2); otherwise a happy mover says so.
    private func react(moved r: Int, before: Set<Int>) {
        let fresh = upset().subtracting(before)
        let n = (feedback?.n ?? 0) + 1
        if let s = fresh.contains(r) ? r : fresh.min() {
            wrongMoves += 1
            feedback = FeedbackEvent(good: false, n: n)
            say(s, .upset)
        } else {
            feedback = FeedbackEvent(good: true, n: n)
            if mood(r) == .happy { say(r, .happy) }
        }
        afterMove()
    }

    private func afterMove() {
        guard !isSolved else { return }
        if features.guideEveryMove { guideNext() }
        if let n = features.nudgeAfterWrongMoves, wrongMoves >= n { nudge() }
    }

    private func say(_ r: Int, _ line: Cast.Line) {
        if let t = Cast.line(id(r), line) { bubble = Bubble(resident: r, text: t) }
    }

    private func commit(_ b: [Int: Int]) {
        history.append(board)
        board = b
        changed()
    }

    private func changed() {
        hint = nil
        mistakes = []
        guide = nil
        moveCount += 1
        onChange(board)
    }

    // MARK: helpers (design/05 §3–4)

    private func nextPlacement() -> Placement? {
        if case .next(let seg) = engine?.hint(board: board) { return seg.placement }
        return nil
    }

    private func guideNext() {
        guard let p = nextPlacement() else { return }
        guide = p
        hint = HintDisplay(stage: 0, rule: nil, residents: [p.resident], unit: p.unit, text: [])
    }

    /// L2: light the right unit after repeated upsets.
    private func nudge() {
        guard let p = nextPlacement() else { return }
        hint = HintDisplay(stage: 0, rule: nil, residents: [p.resident], unit: p.unit, text: [])
    }

    private var inconsistentText: String {
        if features.check { return "Someone is in the wrong unit. Try Check." }
        if features.undo { return "Someone is in the wrong unit. Try Undo." }
        return "Someone is in the wrong unit."
    }

    /// Idle help in L4–10: tier 1 only, never counted against the daily quota (design/03 §3).
    func showAutoHint() {
        guard hint == nil, !isSolved else { return }
        reveal(stage: 0, tiers: [1])
    }

    /// Each tap goes one step further along `features.hintTiers` for the same move.
    func askHint() {
        let tiers = features.hintTiers
        guard !tiers.isEmpty else { return }
        let stage = hint.map { min($0.stage + 1, tiers.count - 1) } ?? 0
        reveal(stage: stage, tiers: tiers)
    }

    private func reveal(stage: Int, tiers: [Int]) {
        guard let engine else { return }
        switch engine.hint(board: board) {
        case .solved:
            hint = nil
        case .inconsistent(let rule):
            hint = HintDisplay(stage: 0, rule: rule, residents: [], unit: nil, text: [inconsistentText])
        case .next(let seg):
            let shown = Set(tiers.prefix(stage + 1))
            var h = HintDisplay(stage: stage, rule: seg.tier1Rule, residents: Set(seg.tier1Residents), unit: nil, text: [])
            if shown.contains(2) {
                h.residents = [seg.placement.resident]
                h.unit = seg.placement.unit
            }
            if shown.contains(3) {
                h.text = HintText.sentences(seg.steps, puzzle: puzzle).map { HintText.english($0) }
            }
            hint = h
        }
    }

    func checkMistakes() {
        guard features.check, let engine else { return }
        mistakes = Set(engine.mistakes(board: board))
    }
}
