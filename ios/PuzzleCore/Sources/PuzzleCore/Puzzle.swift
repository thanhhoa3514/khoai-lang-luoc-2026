public enum PuzzleError: Error, Equatable, Sendable {
    case badGrid
    case duplicateResident(String)
    case unknownResident(String)
    case badGiven(String)
    case badRule(index: Int, reason: String)
}

/// A level compiled for the solver. Residents are indexed in ascending `id` order (design/05 §2 rule 1).
public struct Puzzle: Sendable {
    public let level: Level
    public let grid: Grid
    public let residentIDs: [String]
    public let attrs: [[String]]
    public let givens: [Int: Int]
    let rules: [CRule]

    /// Units that stay empty in the solution.
    public var slack: Int { grid.count - residentIDs.count }

    public init(_ level: Level) throws {
        guard level.grid.count == 2, level.grid[0] >= 1, level.grid[1] >= 1, level.grid[0] * level.grid[1] <= 64 else { throw PuzzleError.badGrid }
        let grid = Grid(rows: level.grid[0], cols: level.grid[1])
        let sorted = level.residents.sorted { $0.id < $1.id }
        var index: [String: Int] = [:]
        for (i, r) in sorted.enumerated() {
            if index[r.id] != nil { throw PuzzleError.duplicateResident(r.id) }
            index[r.id] = i
        }
        guard sorted.count <= grid.count, !sorted.isEmpty else { throw PuzzleError.badGrid }
        var givens: [Int: Int] = [:]
        var used: UInt64 = 0
        for g in level.givens {
            guard let r = index[g.resident] else { throw PuzzleError.unknownResident(g.resident) }
            guard g.at.count == 2, grid.contains(floor: g.at[0], unit: g.at[1]) else { throw PuzzleError.badGiven(g.resident) }
            let u = grid.index(floor: g.at[0], unit: g.at[1])
            guard givens[r] == nil, used & bit(u) == 0 else { throw PuzzleError.badGiven(g.resident) }
            givens[r] = u
            used |= bit(u)
        }
        let attrs = sorted.map(\.attrs)
        var compiled: [CRule] = []
        for (i, rule) in level.rules.enumerated() {
            compiled += try CRule.compile(rule, source: i, grid: grid, index: index, attrs: attrs)
        }
        self.level = level
        self.grid = grid
        self.residentIDs = sorted.map(\.id)
        self.attrs = attrs
        self.givens = givens
        self.rules = compiled
    }

    public func residentIndex(_ id: String) -> Int? { residentIDs.firstIndex(of: id) }

    /// Board with givens and the extra placements (resident index → unit index). Nil if two residents share a unit.
    public func state(placements: [Int: Int] = [:]) -> BoardState? {
        var s = BoardState(count: residentIDs.count, all: grid.all)
        for (r, u) in givens.sorted(by: { $0.key < $1.key }) {
            guard s.occupied & bit(u) == 0 else { return nil }
            s.place(r, u)
        }
        for (r, u) in placements.sorted(by: { $0.key < $1.key }) where givens[r] == nil {
            guard u >= 0, u < grid.count, s.occupied & bit(u) == 0, !s.isPlaced(r) else { return nil }
            s.place(r, u)
        }
        return s
    }

    /// "sha256:<hex>" of "id=floor-unit;..." in ascending id order (design/05 §8).
    public func solutionHash(_ solution: [Int]) -> String {
        let text = zip(residentIDs, solution).map { "\($0)=\(grid.label($1))" }.joined(separator: ";")
        return "sha256:" + SHA256.hex(Array(text.utf8))
    }
}

public struct BoardState: Hashable, Sendable {
    public internal(set) var cand: [UInt64]
    /// Unit index or -1.
    public internal(set) var placed: [Int]
    public internal(set) var occupied: UInt64

    init(count: Int, all: UInt64) {
        cand = Array(repeating: all, count: count)
        placed = Array(repeating: -1, count: count)
        occupied = 0
    }

    public func isPlaced(_ r: Int) -> Bool { placed[r] >= 0 }
    public var allPlaced: Bool { !placed.contains(-1) }
    public var unplaced: [Int] { placed.indices.filter { placed[$0] < 0 } }

    mutating func place(_ r: Int, _ u: Int) {
        placed[r] = u
        cand[r] = bit(u)
        occupied |= bit(u)
        for o in cand.indices where o != r && placed[o] < 0 {
            cand[o] &= ~bit(u)
        }
    }

    /// Unit nobody is in and nobody unplaced can still take.
    func isDefinitelyEmpty(_ v: Int) -> Bool {
        if occupied & bit(v) != 0 { return false }
        for r in cand.indices where placed[r] < 0 && cand[r] & bit(v) != 0 { return false }
        return true
    }
}
