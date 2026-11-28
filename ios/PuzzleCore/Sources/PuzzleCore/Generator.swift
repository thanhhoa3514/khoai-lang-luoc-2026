/// Deterministic level generator: same config + seed + `Generator.version` → same level everywhere (design/05 §6).
public struct GeneratorConfig: Codable, Hashable, Sendable {
    public var id: String
    public var rows: Int
    public var cols: Int
    /// Resident ids. Count may be below rows × cols (empty units).
    public var residents: [String]
    /// Fixed attributes per resident id (from npcs.json).
    public var attrs: [String: [String]]
    public var givens: Int
    public var ruleTypes: [RuleType]
    /// At least one rule of each of these types (the rule being taught).
    public var required: [RuleType]
    public var tmax: Technique
    /// Require Tmax == tmax, not just ≤.
    public var exactTmax: Bool
    public var scoreMin: Double?
    public var scoreMax: Double?
    public var maxRules: Int
    /// Residents allowed to say rules (design/04 §0: someone can live in a unit before they speak). nil = everyone.
    public var speakers: [String]?
    /// Exact rules that must be in the level and must be needed to solve it (the taught rule, design/01 §4 rule 1).
    /// Unset fields match anything, so `Rule(type: .COLUMN, subject: "walt")` takes whichever column Walt gets.
    public var signature: [Rule]?
    /// Attributes `ATTR_*` rules may name (at most 2 groups per level, design/01 §2). nil = all.
    public var ruleAttrs: [String]?
    /// Most rules the finished level may show (text budget, design/01 §5.2 #7). nil = no limit.
    public var ruleBudget: Int?
    /// Most supposition (T4) steps; design/01 §5.1 allows one per level up to L300. nil = no limit.
    public var maxT4Steps: Int?

    public init(id: String, rows: Int, cols: Int, residents: [String], attrs: [String: [String]] = [:], givens: Int,
                ruleTypes: [RuleType], required: [RuleType] = [], tmax: Technique, exactTmax: Bool = false,
                scoreMin: Double? = nil, scoreMax: Double? = nil, maxRules: Int = 200,
                speakers: [String]? = nil, signature: [Rule]? = nil, ruleAttrs: [String]? = nil,
                ruleBudget: Int? = nil, maxT4Steps: Int? = nil) {
        self.id = id; self.rows = rows; self.cols = cols; self.residents = residents; self.attrs = attrs
        self.givens = givens; self.ruleTypes = ruleTypes; self.required = required; self.tmax = tmax
        self.exactTmax = exactTmax; self.scoreMin = scoreMin; self.scoreMax = scoreMax; self.maxRules = maxRules
        self.speakers = speakers; self.signature = signature; self.ruleAttrs = ruleAttrs
        self.ruleBudget = ruleBudget; self.maxT4Steps = maxT4Steps
    }

    /// Whether a concrete rule fits a signature pattern.
    static func matches(_ r: Rule, _ p: Rule) -> Bool {
        r.type == p.type && r.subject == p.subject
            && (p.object == nil || r.object == p.object) && (p.attr == nil || r.attr == p.attr)
            && (p.floor == nil || r.floor == p.floor) && (p.column == nil || r.column == p.column)
            && (p.negate ?? false) == (r.negate ?? false)
    }
}

public enum Generator {
    /// 0.2.0: speakers, signature rules, rules ordered by first use.
    public static let version = "0.2.0"

    /// Tries seeds from `seed` upward; returns the first level that passes.
    public static func search(_ c: GeneratorConfig, seed: UInt64, tries: Int) -> Level? {
        for i in 0..<UInt64(max(tries, 1)) {
            if let l = generate(c, seed: seed &+ i) { return l }
        }
        return nil
    }

    public static func generate(_ c: GeneratorConfig, seed: UInt64) -> Level? {
        var rng = SplitMix64(seed: seed)
        let n = c.rows * c.cols
        guard c.residents.count <= n, c.residents.count >= 1, c.givens < c.residents.count else { return nil }
        let ids = c.residents.sorted()
        var units = Array(0..<n)
        rng.shuffle(&units)
        let solution = Array(units.prefix(ids.count))
        let residents = ids.map { Resident(id: $0, attrs: c.attrs[$0] ?? []) }
        let grid = Grid(rows: c.rows, cols: c.cols)

        var base = Level(id: c.id, seed: seed, generatorVersion: version, grid: [c.rows, c.cols], givens: [], residents: residents, rules: [])
        guard let skeleton = try? Puzzle(base) else { return nil }
        guard let full = skeleton.state(placements: Dictionary(uniqueKeysWithValues: solution.enumerated().map { ($0.offset, $0.element) })) else { return nil }
        let index = Dictionary(uniqueKeysWithValues: ids.enumerated().map { ($0.element, $0.offset) })
        let allAttrs = Array(Set(residents.flatMap(\.attrs))).filter { c.ruleAttrs?.contains($0) ?? true }.sorted()

        func holds(_ r: Rule) -> Bool {
            guard let cs = try? CRule.compile(r, source: 0, grid: grid, index: index, attrs: residents.map(\.attrs)) else { return false }
            return cs.allSatisfy { !$0.violated(full, grid: grid) }
        }

        var pool: [Rule] = []
        let types = Set(c.ruleTypes)
        for a in ids where c.speakers?.contains(a) ?? true {
            let u = solution[index[a]!]
            if types.contains(.FLOOR), c.rows > 1 { pool.append(Rule(type: .FLOOR, subject: a, floor: grid.floor(of: u))) }
            if types.contains(.COLUMN), c.cols > 1 { pool.append(Rule(type: .COLUMN, subject: a, column: grid.unit(of: u))) }
            if types.contains(.END), c.cols >= 3 {
                let end = grid.unit(of: u) == 1 || grid.unit(of: u) == c.cols
                pool.append(Rule(type: .END, subject: a, negate: !end))
            }
            for t in RuleType.allCases where t.needsObject && types.contains(t) {
                for b in ids where b != a {
                    let r = Rule(type: t, subject: a, object: b)
                    if holds(r) { pool.append(r) }
                }
            }
            for t in [RuleType.ATTR_ADJ, .ATTR_NOT_ADJ, .ATTR_SAME_FLOOR] where types.contains(t) {
                for attr in allAttrs {
                    let r = Rule(type: t, subject: a, attr: attr)
                    if holds(r) { pool.append(r) }
                }
            }
            if types.contains(.EMPTY), ids.count < n {
                let r = Rule(type: .EMPTY, subject: a)
                if holds(r) { pool.append(r) }
            }
        }
        rng.shuffle(&pool)
        // Taught rule types go first so each appears at least once.
        var front: [Rule] = []
        for p in c.signature ?? [] {
            guard let i = pool.firstIndex(where: { GeneratorConfig.matches($0, p) }) else { return nil }
            front.append(pool.remove(at: i))
        }
        for t in c.required where !front.contains(where: { $0.type == t }) {
            guard let i = pool.firstIndex(where: { $0.type == t }) else { return nil }
            front.append(pool.remove(at: i))
        }
        pool = front + pool

        var order = Array(0..<ids.count)
        rng.shuffle(&order)
        // Every rule is unchanged when the building is mirrored left-right, and without a DIRECT_* rule
        // each floor can be mirrored on its own. So one off-centre given goes first, one per floor if needed.
        let centre = c.cols % 2 == 1 ? (c.cols + 1) / 2 : 0
        let offCentre = order.filter { grid.unit(of: solution[$0]) != centre }
        let vertical = !types.isDisjoint(with: [.DIRECT_ABOVE, .DIRECT_BELOW, .NOT_DIRECT_ABOVE])
        var first: [Int] = []
        for r in offCentre where !first.contains(where: { grid.floor(of: solution[$0]) == grid.floor(of: solution[r]) }) {
            first.append(r)
            if vertical { break }
        }
        order = first + order.filter { !first.contains($0) }
        base.givens = order.prefix(c.givens).sorted().map { r in
            let u = solution[r]
            return Given(resident: ids[r], at: [grid.floor(of: u), grid.unit(of: u)])
        }

        func puzzle(_ rules: [Rule]) -> Puzzle? {
            var l = base
            l.rules = rules
            return try? Puzzle(l)
        }
        // Cheap filter first; the human solver (expensive when it fails at T4) only runs on unique sets.
        func unique(_ rules: [Rule]) -> Bool {
            guard let p = puzzle(rules) else { return false }
            return Backtracker(p).count(limit: 2).count == 1
        }
        func solvable(_ rules: [Rule]) -> Bool {
            guard let p = puzzle(rules) else { return false }
            return Solver(p).solve(maxTechnique: c.tmax).outcome == .solved
        }

        // Fail fast when even every true rule leaves several solutions: the givens don't break the mirror symmetry above.
        guard unique(pool) else { return nil }
        var rules: [Rule] = []
        var done = false
        for r in pool {
            rules.append(r)
            if rules.count > c.maxRules { return nil }
            if unique(rules) && solvable(rules) { done = true; break }
        }
        guard done else { return nil }
        // Drop rules that are not needed, newest first, keeping one of each taught type.
        var i = rules.count - 1
        while i >= 0 {
            let r = rules[i]
            let lastOfType = c.required.contains(r.type) && rules.filter { $0.type == r.type }.count == 1
            let signed = (c.signature ?? []).contains { GeneratorConfig.matches(r, $0) }
            if !lastOfType && !signed {
                var trial = rules
                trial.remove(at: i)
                if unique(trial) && solvable(trial) { rules = trial }
            }
            i -= 1
        }

        if let b = c.ruleBudget, rules.count > b { return nil }
        // The taught rule must be the key: without it (or without its whole type) the level no longer works.
        for (i, r) in rules.enumerated() where (c.signature ?? []).contains(where: { GeneratorConfig.matches(r, $0) }) {
            var trial = rules
            trial.remove(at: i)
            if unique(trial) && solvable(trial) { return nil }
        }
        for t in c.required {
            let trial = rules.filter { $0.type != t }
            if unique(trial) && solvable(trial) { return nil }
        }
        // Show rules in the order the solver first uses them, so the top card is always a usable start (design/01 §5.2 #6).
        var ordered = base
        ordered.rules = rules
        guard let first = try? Puzzle(ordered) else { return nil }
        let steps = Solver(first).solve(maxTechnique: c.tmax).steps
        func firstUse(_ i: Int) -> Int { steps.firstIndex { $0.rule == i } ?? steps.count }
        rules = rules.indices.sorted { (firstUse($0), $0) < (firstUse($1), $1) }.map { rules[$0] }

        var level = base
        level.rules = rules
        guard let puzzle = try? Puzzle(level) else { return nil }
        let result = Solver(puzzle).solve(maxTechnique: c.tmax)
        guard let sol = result.solution, sol == solution else { return nil }
        if c.exactTmax && result.tmax != c.tmax { return nil }
        if let m = c.maxT4Steps, result.steps.filter({ $0.technique == .t4 }).count > m { return nil }
        let d = Difficulty(steps: result.steps, grid: grid)
        if let lo = c.scoreMin, d.score < lo { return nil }
        if let hi = c.scoreMax, d.score > hi { return nil }
        level.difficulty = d
        level.solutionHash = puzzle.solutionHash(sol)
        return level
    }
}
