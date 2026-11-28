/// Level JSON (design/01 §9, design/05 §8). Coordinates are [floor, unit], 1-based.
public struct Level: Codable, Hashable, Sendable {
    public var id: String
    public var seed: UInt64?
    public var generatorVersion: String?
    /// [rows, cols]
    public var grid: [Int]
    public var givens: [Given]
    public var residents: [Resident]
    public var rules: [Rule]
    public var difficulty: Difficulty?
    public var solutionHash: String?

    enum CodingKeys: String, CodingKey {
        case id, seed, grid, givens, residents, rules, difficulty
        case generatorVersion = "generator_version"
        case solutionHash = "solution_hash"
    }

    public init(id: String, seed: UInt64? = nil, generatorVersion: String? = nil, grid: [Int], givens: [Given],
                residents: [Resident], rules: [Rule], difficulty: Difficulty? = nil, solutionHash: String? = nil) {
        self.id = id; self.seed = seed; self.generatorVersion = generatorVersion; self.grid = grid
        self.givens = givens; self.residents = residents; self.rules = rules
        self.difficulty = difficulty; self.solutionHash = solutionHash
    }
}

public struct Given: Codable, Hashable, Sendable {
    public var resident: String
    public var at: [Int]
    public init(resident: String, at: [Int]) { self.resident = resident; self.at = at }
}

public struct Resident: Codable, Hashable, Sendable {
    public var id: String
    public var attrs: [String]
    public init(id: String, attrs: [String] = []) { self.id = id; self.attrs = attrs }
}

public enum RuleType: String, Codable, Hashable, Sendable, CaseIterable {
    case ADJ, NOT_ADJ, FLOOR, COLUMN, END, DIRECT_ABOVE, DIRECT_BELOW, NOT_DIRECT_ABOVE
    case SAME_FLOOR, DIFF_FLOOR, HIGHER, LOWER
    case ATTR_ADJ, ATTR_NOT_ADJ, ATTR_SAME_FLOOR, EMPTY

    public var needsObject: Bool {
        switch self {
        case .ADJ, .NOT_ADJ, .DIRECT_ABOVE, .DIRECT_BELOW, .NOT_DIRECT_ABOVE, .SAME_FLOOR, .DIFF_FLOOR, .HIGHER, .LOWER: return true
        default: return false
        }
    }
    public var needsAttr: Bool { self == .ATTR_ADJ || self == .ATTR_NOT_ADJ || self == .ATTR_SAME_FLOOR }
}

/// subject = the resident who says the rule. `floor` for FLOOR, `column` (1 = left) for COLUMN, `negate` for END, `attr` for ATTR_*.
public struct Rule: Codable, Hashable, Sendable {
    public var type: RuleType
    public var subject: String
    public var object: String?
    public var floor: Int?
    public var column: Int?
    public var negate: Bool?
    public var attr: String?

    public init(type: RuleType, subject: String, object: String? = nil, floor: Int? = nil, column: Int? = nil, negate: Bool? = nil, attr: String? = nil) {
        self.type = type; self.subject = subject; self.object = object
        self.floor = floor; self.column = column; self.negate = negate; self.attr = attr
    }
}

public struct Difficulty: Codable, Hashable, Sendable {
    public var score: Double
    public var tmax: String
    public var steps: Int
    public var byTechnique: [String: Int]

    enum CodingKeys: String, CodingKey {
        case score, tmax, steps
        case byTechnique = "by_technique"
    }

    public init(score: Double, tmax: String, steps: Int, byTechnique: [String: Int]) {
        self.score = score; self.tmax = tmax; self.steps = steps; self.byTechnique = byTechnique
    }
}

/// Bundled or downloaded pack: { "pack_key": "curated-001", "version": 1, "levels": [...] }.
public struct LevelPack: Codable, Hashable, Sendable {
    public var packKey: String
    public var version: Int
    public var levels: [Level]
    enum CodingKeys: String, CodingKey {
        case packKey = "pack_key"
        case version, levels
    }
    public init(packKey: String, version: Int, levels: [Level]) {
        self.packKey = packKey; self.version = version; self.levels = levels
    }
}
