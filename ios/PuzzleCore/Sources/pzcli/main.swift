import Foundation
import PuzzleCore

// pzcli generate ... [--speakers a,b] [--signature END:priya,DIRECT_BELOW:june:mabel] [--rule-attrs pet,musician]
// pzcli generate --id L6 --grid 2x3 --residents mabel,june,dex --givens 1 --rules ADJ,NOT_ADJ --require NOT_ADJ --tmax T2 [--exact] [--attr mabel=cat] [--score 20-35] [--seed 1] [--tries 2000]
// pzcli validate pack.json
// pzcli explain pack.json L6

func fail(_ msg: String) -> Never {
    FileHandle.standardError.write(Data((msg + "\n").utf8))
    exit(1)
}

var args = Array(CommandLine.arguments.dropFirst())
guard let cmd = args.first else { fail("usage: pzcli generate|validate|explain ...") }
args.removeFirst()

func option(_ name: String) -> String? {
    guard let i = args.firstIndex(of: "--" + name), i + 1 < args.count else { return nil }
    return args[i + 1]
}
func list(_ name: String) -> [String] { option(name)?.split(separator: ",").map(String.init) ?? [] }
func ruleType(_ s: String) -> RuleType {
    guard let t = RuleType(rawValue: s) else { fail("bad rule \(s)") }
    return t
}
/// --signature TYPE:subject[:object|attr|not|column]; several separated by ","
func signature() -> [Rule]? {
    let items = list("signature")
    guard !items.isEmpty else { return nil }
    return items.map { s in
        let p = s.split(separator: ":").map(String.init)
        guard p.count >= 2 else { fail("bad signature \(s)") }
        let t = ruleType(p[0])
        var r = Rule(type: t, subject: p[1])
        if p.count > 2 {
            switch t {
            case .ATTR_ADJ, .ATTR_NOT_ADJ, .ATTR_SAME_FLOOR: r.attr = p[2]
            case .END: r.negate = p[2] == "not"
            case .COLUMN: r.column = Int(p[2])
            case .FLOOR: r.floor = Int(p[2])
            default: r.object = p[2]
            }
        }
        return r
    }
}
func optionalList(_ name: String) -> [String]? { option(name) == nil ? nil : list(name) }
func technique(_ s: String) -> Technique {
    guard let t = Technique(rawValue: Int(s.dropFirst()) ?? 0) else { fail("bad technique \(s)") }
    return t
}

let encoder = JSONEncoder()
encoder.outputFormatting = [.prettyPrinted, .sortedKeys]

func loadPack(_ path: String) -> LevelPack {
    guard let data = FileManager.default.contents(atPath: path) else { fail("cannot read \(path)") }
    do { return try JSONDecoder().decode(LevelPack.self, from: data) } catch { fail("bad pack: \(error)") }
}

switch cmd {
case "generate":
    guard let id = option("id"), let g = option("grid")?.split(separator: "x").compactMap({ Int($0) }), g.count == 2 else {
        fail("need --id and --grid RxC")
    }
    var attrs: [String: [String]] = [:]
    for a in list("attr") {
        let kv = a.split(separator: "=")
        if kv.count == 2 { attrs[String(kv[0]), default: []].append(String(kv[1])) }
    }
    let score = option("score")?.split(separator: "-").compactMap { Double($0) }
    let c = GeneratorConfig(
        id: id, rows: g[0], cols: g[1], residents: list("residents"), attrs: attrs,
        givens: Int(option("givens") ?? "0") ?? 0,
        ruleTypes: list("rules").map(ruleType),
        required: list("require").map(ruleType),
        tmax: technique(option("tmax") ?? "T4"), exactTmax: args.contains("--exact"),
        scoreMin: score?.first, scoreMax: score?.last, maxRules: Int(option("max-rules") ?? "200") ?? 200,
        speakers: optionalList("speakers"), signature: signature(), ruleAttrs: optionalList("rule-attrs"),
        ruleBudget: option("rule-budget").flatMap { Int($0) }, maxT4Steps: option("max-t4").flatMap { Int($0) })
    guard let level = Generator.search(c, seed: UInt64(option("seed") ?? "1") ?? 1, tries: Int(option("tries") ?? "2000") ?? 2000) else {
        fail("no level found for \(id)")
    }
    print(String(decoding: try encoder.encode(level), as: UTF8.self))

case "stats":
    // Same flags as generate; prints how often each Tmax comes out over --tries seeds.
    guard let id = option("id"), let g = option("grid")?.split(separator: "x").compactMap({ Int($0) }), g.count == 2 else {
        fail("need --id and --grid RxC")
    }
    var attrs: [String: [String]] = [:]
    for a in list("attr") {
        let kv = a.split(separator: "=")
        if kv.count == 2 { attrs[String(kv[0]), default: []].append(String(kv[1])) }
    }
    let c = GeneratorConfig(id: id, rows: g[0], cols: g[1], residents: list("residents"), attrs: attrs,
                            givens: Int(option("givens") ?? "0") ?? 0, ruleTypes: list("rules").map(ruleType),
                            required: list("require").map(ruleType), tmax: technique(option("tmax") ?? "T4"),
                            maxRules: Int(option("max-rules") ?? "200") ?? 200)
    var hist: [String: Int] = [:]
    var scores: [Double] = []
    var ruleCounts: [Int] = []
    let seed = UInt64(option("seed") ?? "1") ?? 1
    for i in 0..<UInt64(Int(option("tries") ?? "200") ?? 200) {
        guard let l = Generator.generate(c, seed: seed + i), let d = l.difficulty else { hist["fail", default: 0] += 1; continue }
        hist[d.tmax, default: 0] += 1
        scores.append(d.score)
        ruleCounts.append(l.rules.count)
    }
    ruleCounts.sort()
    scores.sort()
    print(hist.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }.joined(separator: " "))
    if !scores.isEmpty { print("score min \(scores.first!) median \(scores[scores.count / 2]) max \(scores.last!)"); print("rules min \(ruleCounts.first!) median \(ruleCounts[ruleCounts.count / 2]) max \(ruleCounts.last!)") }

case "finalize":
    // Fills solution_hash and difficulty of hand-made levels; refuses levels that are not unique or not solvable.
    guard let path = args.first else { fail("need pack path") }
    var pack = loadPack(path)
    for i in pack.levels.indices {
        var l = pack.levels[i]
        l.generatorVersion = l.generatorVersion ?? "hand"
        guard let p = try? Puzzle(l) else { fail("\(l.id): invalid") }
        let n = Backtracker(p).count(limit: 2).count
        guard n == 1 else { fail("\(l.id): \(n == 0 ? "no" : "several") solutions") }
        let r = Solver(p).solve()
        guard let sol = r.solution else { fail("\(l.id): solver \(r.outcome)") }
        l.difficulty = Difficulty(steps: r.steps, grid: p.grid)
        l.solutionHash = p.solutionHash(sol)
        pack.levels[i] = l
    }
    print(String(decoding: try encoder.encode(pack), as: UTF8.self))

case "validate":
    guard let path = args.first else { fail("need pack path") }
    let pack = loadPack(path)
    var bad = 0
    for l in pack.levels {
        let r = Validation.check(l)
        let d = r.difficulty.map { "score \($0.score) \($0.tmax) steps \($0.steps)" } ?? ""
        print("\(r.ok ? "ok  " : "FAIL") \(l.id) \(d) \(r.problems.joined(separator: "; "))")
        if !r.ok { bad += 1 }
    }
    if bad > 0 { fail("\(bad) level(s) failed") }

case "explain":
    guard args.count >= 2 else { fail("need pack path and level id") }
    let pack = loadPack(args[0])
    guard let level = pack.levels.first(where: { $0.id == args[1] }), let p = try? Puzzle(level) else { fail("level not found") }
    let r = Solver(p).solve()
    for s in HintText.sentences(r.steps, puzzle: p) { print("[\(s.key)] " + HintText.english(s)) }

default:
    fail("unknown command \(cmd)")
}
