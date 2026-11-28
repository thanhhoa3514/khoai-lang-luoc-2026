/// Solver form of a rule. ATTR_NOT_ADJ compiles to one binary NOT_ADJ per resident with the attribute.
struct CRule: Sendable {
    enum Kind: Sendable {
        /// FLOOR, COLUMN, END: units the subject may take.
        case unary(allowed: UInt64)
        /// rel[ua] = units b may take when a is at ua; inv[ub] = units a may take when b is at ub.
        case binary(b: Int, rel: [UInt64], inv: [UInt64])
        /// ATTR_ADJ, ATTR_SAME_FLOOR: some witness sits in rel[ua]. rel is symmetric.
        case exists(witnesses: [Int], rel: [UInt64])
        /// EMPTY: some horizontal neighbor of a stays empty.
        case emptyNeighbor
    }

    let source: Int
    let type: RuleType
    let a: Int
    let kind: Kind

    static func compile(_ rule: Rule, source: Int, grid: Grid, index: [String: Int], attrs: [[String]]) throws -> [CRule] {
        guard let a = index[rule.subject] else { throw PuzzleError.unknownResident(rule.subject) }
        let n = grid.count
        func binary(_ b: Int, _ p: (Int, Int) -> Bool) -> Kind {
            var rel = [UInt64](repeating: 0, count: n)
            var inv = [UInt64](repeating: 0, count: n)
            for u in 0..<n {
                for v in 0..<n where u != v && p(u, v) {
                    rel[u] |= bit(v)
                    inv[v] |= bit(u)
                }
            }
            return .binary(b: b, rel: rel, inv: inv)
        }
        let f = grid.floor(of:), c = grid.unit(of:)
        let adj: (Int, Int) -> Bool = { u, v in grid.neighbors[u] & bit(v) != 0 }

        if rule.type.needsObject {
            guard let o = rule.object, let b = index[o] else { throw PuzzleError.badRule(index: source, reason: "object") }
            guard b != a else { throw PuzzleError.badRule(index: source, reason: "object == subject") }
            let k: Kind
            switch rule.type {
            case .ADJ: k = binary(b, adj)
            case .NOT_ADJ: k = binary(b) { !adj($0, $1) }
            case .DIRECT_ABOVE: k = binary(b) { c($0) == c($1) && f($0) == f($1) + 1 }
            case .DIRECT_BELOW: k = binary(b) { c($0) == c($1) && f($0) + 1 == f($1) }
            case .NOT_DIRECT_ABOVE: k = binary(b) { !(c($0) == c($1) && f($0) == f($1) + 1) }
            case .SAME_FLOOR: k = binary(b) { f($0) == f($1) }
            case .DIFF_FLOOR: k = binary(b) { f($0) != f($1) }
            case .HIGHER: k = binary(b) { f($0) > f($1) }
            case .LOWER: k = binary(b) { f($0) < f($1) }
            default: fatalError("unreachable")
            }
            return [CRule(source: source, type: rule.type, a: a, kind: k)]
        }
        switch rule.type {
        case .FLOOR:
            guard let fl = rule.floor, (1...grid.rows).contains(fl) else { throw PuzzleError.badRule(index: source, reason: "floor") }
            return [CRule(source: source, type: .FLOOR, a: a, kind: .unary(allowed: grid.floorMasks[fl - 1]))]
        case .COLUMN:
            guard let col = rule.column, (1...grid.cols).contains(col) else { throw PuzzleError.badRule(index: source, reason: "column") }
            var allowed: UInt64 = 0
            for u in 0..<n where c(u) == col { allowed |= bit(u) }
            return [CRule(source: source, type: .COLUMN, a: a, kind: .unary(allowed: allowed))]
        case .END:
            var ends: UInt64 = 0
            for u in 0..<n where c(u) == 1 || c(u) == grid.cols { ends |= bit(u) }
            let allowed = (rule.negate ?? false) ? grid.all & ~ends : ends
            return [CRule(source: source, type: .END, a: a, kind: .unary(allowed: allowed))]
        case .ATTR_ADJ, .ATTR_NOT_ADJ, .ATTR_SAME_FLOOR:
            guard let attr = rule.attr else { throw PuzzleError.badRule(index: source, reason: "attr") }
            let ws = attrs.indices.filter { $0 != a && attrs[$0].contains(attr) }
            guard !ws.isEmpty else { throw PuzzleError.badRule(index: source, reason: "no resident has \(attr)") }
            if rule.type == .ATTR_NOT_ADJ {
                return ws.map { w in CRule(source: source, type: .ATTR_NOT_ADJ, a: a, kind: binary(w) { u, v in !adj(u, v) }) }
            }
            let rel: [UInt64] = rule.type == .ATTR_ADJ
                ? grid.neighbors
                : (0..<n).map { grid.floorMask(ofUnit: $0) & ~bit($0) }
            return [CRule(source: source, type: rule.type, a: a, kind: .exists(witnesses: ws, rel: rel))]
        case .EMPTY:
            return [CRule(source: source, type: .EMPTY, a: a, kind: .emptyNeighbor)]
        default:
            fatalError("unreachable")
        }
    }

    /// Everyone the rule talks about is placed and it holds.
    func satisfied(_ s: BoardState, grid: Grid) -> Bool {
        switch kind {
        case .unary(let allowed):
            return s.isPlaced(a) && allowed & bit(s.placed[a]) != 0
        case .binary(let b, let rel, _):
            return s.isPlaced(a) && s.isPlaced(b) && rel[s.placed[a]] & bit(s.placed[b]) != 0
        case .exists(let ws, let rel):
            guard s.isPlaced(a) else { return false }
            let near = rel[s.placed[a]]
            return ws.contains { s.isPlaced($0) && near & bit(s.placed[$0]) != 0 }
        case .emptyNeighbor:
            return s.isPlaced(a) && s.allPlaced && grid.neighbors[s.placed[a]] & ~s.occupied != 0
        }
    }

    /// The rule can no longer hold given placed residents.
    func violated(_ s: BoardState, grid: Grid) -> Bool {
        switch kind {
        case .unary(let allowed):
            return s.isPlaced(a) && allowed & bit(s.placed[a]) == 0
        case .binary(let b, let rel, _):
            return s.isPlaced(a) && s.isPlaced(b) && rel[s.placed[a]] & bit(s.placed[b]) == 0
        case .exists(let ws, let rel):
            guard s.isPlaced(a) else { return false }
            let near = rel[s.placed[a]]
            for w in ws {
                if s.isPlaced(w) { if near & bit(s.placed[w]) != 0 { return false } }
                else if s.cand[w] & near != 0 { return false }
            }
            return true
        case .emptyNeighbor:
            return s.isPlaced(a) && grid.neighbors[s.placed[a]] & ~s.occupied == 0
        }
    }
}
