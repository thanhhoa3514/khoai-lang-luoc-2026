public enum Technique: Int, Comparable, Codable, Hashable, Sendable, CaseIterable {
    case t1 = 1, t2, t3, t4
    public static func < (l: Technique, r: Technique) -> Bool { l.rawValue < r.rawValue }
    public var name: String { "T\(rawValue)" }
    /// Step cost in the difficulty score (design/01 §3.1).
    public var cost: Double { [1, 2, 4, 8][rawValue - 1] }
}

public enum Contradiction: Hashable, Sendable {
    case residentHasNoUnit(Int)
    case ruleBroken(Int)
    case unitUnfilled(Int)
}

public struct Change: Hashable, Sendable {
    public var resident: Int
    public var eliminated: UInt64
    public var remaining: UInt64
}

public struct Placement: Hashable, Sendable {
    public var resident: Int
    public var unit: Int
    public init(resident: Int, unit: Int) { self.resident = resident; self.unit = unit }
}

public struct Step: Hashable, Sendable {
    public enum Kind: Hashable, Sendable {
        /// T1/T3: one rule removes candidates.
        case rule
        /// T2: the resident has one unit left.
        case nakedSingle
        /// T2: only one resident can take the unit.
        case hiddenSingle
        /// T1: one free unit is left in the whole building.
        case lastUnit
        /// T3: two residents share the same two units.
        case lockedPair
        /// T4: placing `resident` at `unit` leads to `consequence`.
        case hypothesis(resident: Int, unit: Int, consequence: Contradiction)
    }
    public var technique: Technique
    public var kind: Kind
    /// Index into `level.rules`.
    public var rule: Int?
    /// Residents named in the explanation; the first is the one acted on.
    public var residents: [Int]
    /// For T3: units the other resident can still take.
    public var otherUnits: UInt64
    public var changes: [Change]
    public var placements: [Placement]
}

public struct SolveResult: Sendable {
    public enum Outcome: Hashable, Sendable {
        case solved
        case stuck
        case contradiction(Contradiction)
        /// Stopped after the first step that placed someone.
        case paused
    }
    public var outcome: Outcome
    public var steps: [Step]
    public var state: BoardState

    public var solution: [Int]? { outcome == .solved ? state.placed : nil }
    public var tmax: Technique { steps.map(\.technique).max() ?? .t1 }
}

/// Human-style solver (design/05 §2). Always applies the lowest technique that changes the board,
/// scanning rules in level order and residents in id order, then restarts from T1.
public struct Solver: Sendable {
    public let puzzle: Puzzle
    public init(_ puzzle: Puzzle) { self.puzzle = puzzle }

    var grid: Grid { puzzle.grid }

    public func solve(from start: BoardState? = nil, maxTechnique: Technique = .t4, untilPlacement: Bool = false) -> SolveResult {
        var s = start ?? puzzle.state()!
        var steps: [Step] = []
        while true {
            if let c = contradiction(s) { return SolveResult(outcome: .contradiction(c), steps: steps, state: s) }
            if s.allPlaced { return SolveResult(outcome: .solved, steps: steps, state: s) }
            guard let step = nextStep(&s, maxTechnique: maxTechnique) else {
                return SolveResult(outcome: .stuck, steps: steps, state: s)
            }
            steps.append(step)
            if untilPlacement && !step.placements.isEmpty {
                if let c = contradiction(s) { return SolveResult(outcome: .contradiction(c), steps: steps, state: s) }
                return SolveResult(outcome: s.allPlaced ? .solved : .paused, steps: steps, state: s)
            }
        }
    }

    public func contradiction(_ s: BoardState) -> Contradiction? {
        for r in s.cand.indices where !s.isPlaced(r) && s.cand[r] == 0 { return .residentHasNoUnit(r) }
        for c in puzzle.rules where c.violated(s, grid: grid) { return .ruleBroken(c.source) }
        if puzzle.slack == 0 {
            for v in 0..<grid.count where s.isDefinitelyEmpty(v) { return .unitUnfilled(v) }
        }
        return nil
    }

    func nextStep(_ s: inout BoardState, maxTechnique: Technique) -> Step? {
        for c in puzzle.rules {
            if let st = t1(c, &s) { return st }
        }
        if maxTechnique >= .t2, let st = t2(&s) { return st }
        if maxTechnique >= .t3 {
            for c in puzzle.rules {
                if let st = t3(c, &s) { return st }
            }
            if let st = lockedPair(&s) { return st }
        }
        if maxTechnique >= .t4, let st = t4(&s) { return st }
        return nil
    }

    // MARK: - Applying changes

    /// Removes units outside `keep` from r. Places r if one unit is left.
    private func restrict(_ s: inout BoardState, _ r: Int, keep: UInt64, technique: Technique, kind: Step.Kind,
                          rule: Int?, residents: [Int], otherUnits: UInt64 = 0) -> Step? {
        guard !s.isPlaced(r) else { return nil }
        let gone = s.cand[r] & ~keep
        guard gone != 0 else { return nil }
        s.cand[r] &= keep
        var step = Step(technique: technique, kind: kind, rule: rule, residents: residents, otherUnits: otherUnits,
                        changes: [Change(resident: r, eliminated: gone, remaining: s.cand[r])], placements: [])
        if s.cand[r].bitCount == 1 {
            let u = s.cand[r].lowestBit
            s.place(r, u)
            step.placements.append(Placement(resident: r, unit: u))
        }
        return step
    }

    private func mask(_ m: UInt64, where p: (Int) -> Bool) -> UInt64 {
        var out: UInt64 = 0
        for u in m.bitIndices where p(u) { out |= bit(u) }
        return out
    }

    // MARK: - T1: one rule on its own

    private func t1(_ c: CRule, _ s: inout BoardState) -> Step? {
        let a = c.a
        switch c.kind {
        case .unary(let allowed):
            return restrict(&s, a, keep: allowed, technique: .t1, kind: .rule, rule: c.source, residents: [a])
        case .binary(let b, let rel, let inv):
            if s.isPlaced(b), !s.isPlaced(a) {
                return restrict(&s, a, keep: inv[s.placed[b]], technique: .t1, kind: .rule, rule: c.source, residents: [a, b], otherUnits: bit(s.placed[b]))
            }
            if s.isPlaced(a), !s.isPlaced(b) {
                return restrict(&s, b, keep: rel[s.placed[a]], technique: .t1, kind: .rule, rule: c.source, residents: [b, a], otherUnits: bit(s.placed[a]))
            }
            return nil
        case .exists(let ws, let rel):
            var placedW: UInt64 = 0
            var open: [Int] = []
            for w in ws { if s.isPlaced(w) { placedW |= bit(s.placed[w]) } else { open.append(w) } }
            if !s.isPlaced(a) {
                let free = ~s.occupied
                let keep = open.isEmpty
                    ? mask(s.cand[a]) { rel[$0] & placedW != 0 }
                    : mask(s.cand[a]) { rel[$0] & (placedW | free) != 0 }
                return restrict(&s, a, keep: keep, technique: .t1, kind: .rule, rule: c.source, residents: [a])
            }
            let near = rel[s.placed[a]]
            if near & placedW != 0 { return nil }
            if open.count == 1 {
                return restrict(&s, open[0], keep: near, technique: .t1, kind: .rule, rule: c.source, residents: [open[0], a], otherUnits: bit(s.placed[a]))
            }
            return nil
        case .emptyNeighbor:
            if !s.isPlaced(a) {
                let keep = mask(s.cand[a]) { grid.neighbors[$0] & ~s.occupied != 0 }
                return restrict(&s, a, keep: keep, technique: .t1, kind: .rule, rule: c.source, residents: [a])
            }
            let free = grid.neighbors[s.placed[a]] & ~s.occupied
            guard free.bitCount == 1 else { return nil }
            // Only one free unit next to a: it must stay empty.
            var step = Step(technique: .t1, kind: .rule, rule: c.source, residents: [a], otherUnits: free, changes: [], placements: [])
            for r in s.unplaced where s.cand[r] & free != 0 {
                s.cand[r] &= ~free
                step.changes.append(Change(resident: r, eliminated: free, remaining: s.cand[r]))
            }
            guard !step.changes.isEmpty else { return nil }
            for ch in step.changes where !s.isPlaced(ch.resident) && s.cand[ch.resident].bitCount == 1 {
                let u = s.cand[ch.resident].lowestBit
                s.place(ch.resident, u)
                step.placements.append(Placement(resident: ch.resident, unit: u))
            }
            return step
        }
    }

    // MARK: - T2: singles

    private func t2(_ s: inout BoardState) -> Step? {
        for r in s.unplaced where s.cand[r].bitCount == 1 {
            let u = s.cand[r].lowestBit
            s.place(r, u)
            // Only one free unit left anywhere: nothing to combine, so it counts as T1.
            let last = (grid.all & ~s.occupied) == 0 && s.unplaced.isEmpty && puzzle.slack == 0
            return Step(technique: last ? .t1 : .t2, kind: last ? .lastUnit : .nakedSingle, rule: nil, residents: [r], otherUnits: 0,
                        changes: [], placements: [Placement(resident: r, unit: u)])
        }
        guard puzzle.slack == 0 else { return nil }
        for v in 0..<grid.count where s.occupied & bit(v) == 0 {
            let holders = s.unplaced.filter { s.cand[$0] & bit(v) != 0 }
            if holders.count == 1 {
                let r = holders[0]
                let gone = s.cand[r] & ~bit(v)
                s.place(r, v)
                return Step(technique: .t2, kind: .hiddenSingle, rule: nil, residents: [r], otherUnits: 0,
                            changes: [Change(resident: r, eliminated: gone, remaining: bit(v))],
                            placements: [Placement(resident: r, unit: v)])
            }
        }
        return nil
    }

    // MARK: - T3: two unplaced residents together

    private func t3(_ c: CRule, _ s: inout BoardState) -> Step? {
        let a = c.a
        switch c.kind {
        case .unary, .emptyNeighbor:
            return nil
        case .binary(let b, let rel, let inv):
            guard !s.isPlaced(a), !s.isPlaced(b) else { return nil }
            let cb = s.cand[b], ca = s.cand[a]
            let keepA = mask(ca) { rel[$0] & cb & ~bit($0) != 0 }
            if let st = restrict(&s, a, keep: keepA, technique: .t3, kind: .rule, rule: c.source, residents: [a, b], otherUnits: cb) { return st }
            let keepB = mask(cb) { inv[$0] & ca & ~bit($0) != 0 }
            return restrict(&s, b, keep: keepB, technique: .t3, kind: .rule, rule: c.source, residents: [b, a], otherUnits: ca)
        case .exists(let ws, let rel):
            var placedW: UInt64 = 0
            var open: [Int] = []
            for w in ws { if s.isPlaced(w) { placedW |= bit(s.placed[w]) } else { open.append(w) } }
            if !s.isPlaced(a) {
                let keep = mask(s.cand[a]) { u in
                    if rel[u] & placedW != 0 { return true }
                    return open.contains { s.cand[$0] & rel[u] & ~bit(u) != 0 }
                }
                let union = open.reduce(UInt64(0)) { $0 | s.cand[$1] }
                return restrict(&s, a, keep: keep, technique: .t3, kind: .rule, rule: c.source,
                                residents: [a] + open.prefix(1), otherUnits: union)
            }
            let near = rel[s.placed[a]]
            if near & placedW != 0 { return nil }
            let able = open.filter { s.cand[$0] & near != 0 }
            if able.count == 1 {
                return restrict(&s, able[0], keep: near, technique: .t3, kind: .rule, rule: c.source, residents: [able[0], a], otherUnits: bit(s.placed[a]))
            }
            return nil
        }
    }

    private func lockedPair(_ s: inout BoardState) -> Step? {
        let open = s.unplaced
        for (i, a) in open.enumerated() where s.cand[a].bitCount == 2 {
            for b in open[(i + 1)...] where s.cand[b] == s.cand[a] {
                let pair = s.cand[a]
                var step = Step(technique: .t3, kind: .lockedPair, rule: nil, residents: [a, b], otherUnits: pair, changes: [], placements: [])
                for r in open where r != a && r != b && s.cand[r] & pair != 0 {
                    s.cand[r] &= ~pair
                    step.changes.append(Change(resident: r, eliminated: pair, remaining: s.cand[r]))
                }
                guard !step.changes.isEmpty else { continue }
                for ch in step.changes where !s.isPlaced(ch.resident) && s.cand[ch.resident].bitCount == 1 {
                    let u = s.cand[ch.resident].lowestBit
                    s.place(ch.resident, u)
                    step.placements.append(Placement(resident: ch.resident, unit: u))
                }
                return step
            }
        }
        return nil
    }

    // MARK: - T4: one level of supposition

    private func t4(_ s: inout BoardState) -> Step? {
        for r in s.unplaced {
            for u in s.cand[r].bitIndices {
                var h = s
                h.place(r, u)
                let inner = solve(from: h, maxTechnique: .t3)
                if case .contradiction(let why) = inner.outcome {
                    return restrict(&s, r, keep: ~bit(u), technique: .t4,
                                    kind: .hypothesis(resident: r, unit: u, consequence: why), rule: nil, residents: [r])
                }
            }
        }
        return nil
    }
}
