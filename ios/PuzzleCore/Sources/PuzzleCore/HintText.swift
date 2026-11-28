/// Tier 3 sentences as template key + parameters (design/05 §5). The app localizes by key;
/// `english` is the reference text, also used by pzcli and tests.
public struct HintSentence: Hashable, Sendable {
    public var key: String
    /// Resident params hold resident ids; the app swaps in display names.
    public var residents: [String: String]
    public var values: [String: String]
    /// Units to light up while this sentence shows.
    public var highlight: UInt64
    public var rule: Int?
}

public enum HintText {
    public static func sentences(_ steps: [Step], puzzle: Puzzle) -> [HintSentence] {
        var out: [HintSentence] = []
        var merged: [Step] = []
        // Consecutive T1 steps of the same rule become one sentence.
        for st in steps {
            if var last = merged.last, last.technique == .t1, st.technique == .t1, last.rule != nil, last.rule == st.rule,
               last.residents.first == st.residents.first {
                last.changes += st.changes
                last.placements += st.placements
                merged[merged.count - 1] = last
            } else {
                merged.append(st)
            }
        }
        for st in merged { out.append(sentence(st, puzzle: puzzle)) }
        return out
    }

    static func sentence(_ st: Step, puzzle: Puzzle) -> HintSentence {
        let g = puzzle.grid
        let id = { (r: Int) in puzzle.residentIDs[r] }
        let target = st.changes.first?.resident ?? st.placements.first?.resident ?? st.residents.first ?? 0
        let eliminated = st.changes.filter { $0.resident == target }.reduce(UInt64(0)) { $0 | $1.eliminated }
        var res = ["A": id(target)]
        var vals: [String: String] = ["units": g.labels(eliminated)]
        if let p = st.placements.first { res["P"] = id(p.resident); vals["placed"] = g.label(p.unit) }
        var hl = eliminated | st.placements.reduce(UInt64(0)) { $0 | bit($1.unit) }
        let key: String
        switch st.kind {
        case .nakedSingle:
            key = "hint.t3.T2.naked"
            vals["unit"] = g.label(st.placements[0].unit)
        case .lastUnit:
            key = "hint.t3.T1.last"
            vals["unit"] = g.label(st.placements[0].unit)
        case .hiddenSingle:
            key = "hint.t3.T2.hidden"
            vals["unit"] = g.label(st.placements[0].unit)
        case .lockedPair:
            key = "hint.t3.T3.pair"
            res["A"] = id(st.residents[0]); res["B"] = id(st.residents[1])
            vals["units"] = g.labels(st.otherUnits)
            hl = st.otherUnits
        case .hypothesis(let r, let u, let why):
            key = "hint.t3.T4"
            res["A"] = id(r)
            vals["unit"] = g.label(u)
            switch why {
            case .residentHasNoUnit(let x): vals["consequence"] = "noUnit"; res["X"] = id(x)
            case .ruleBroken(let i): vals["consequence"] = "ruleBroken"; vals["rule"] = ruleSentence(puzzle.level.rules[i], rows: g.rows)
            case .unitUnfilled(let v): vals["consequence"] = "unitUnfilled"; vals["empty"] = g.label(v)
            }
            hl = bit(u)
        case .rule:
            let rule = puzzle.level.rules[st.rule ?? 0]
            key = "hint.t3.\(st.technique.name).\(rule.type.rawValue)"
            vals["rule"] = ruleSentence(rule, rows: g.rows)
            vals["remaining"] = g.labels(st.changes.first?.remaining ?? 0)
            if st.residents.count > 1 {
                let other = st.residents[1]
                res["B"] = id(other)
                vals["otherUnits"] = g.labels(st.otherUnits)
            }
            if rule.type == .EMPTY, st.otherUnits != 0 { vals["emptyUnit"] = g.labels(st.otherUnits); hl |= st.otherUnits }
        }
        return HintSentence(key: key, residents: res, values: vals, highlight: hl, rule: st.rule)
    }

    /// Third-person rule text used inside hints.
    public static func ruleSentence(_ r: Rule, rows: Int, name: (String) -> String = displayName) -> String {
        let a = name(r.subject), b = r.object.map(name) ?? ""
        let attr = r.attr ?? ""
        switch r.type {
        case .ADJ: return "\(a) wants to live next to \(b)."
        case .NOT_ADJ: return "\(a) won't live next to \(b)."
        case .FLOOR: return "\(a) lives on the \(floorWord(r.floor ?? 1, rows: rows)) floor."
        case .COLUMN: return "\(a) lives in the \(ordinal(r.column ?? 1)) unit from the left."
        case .END: return (r.negate ?? false) ? "\(a) doesn't want an end unit." : "\(a) wants an end unit."
        case .DIRECT_ABOVE: return "\(a) lives right above \(b)."
        case .DIRECT_BELOW: return "\(a) lives right below \(b)."
        case .NOT_DIRECT_ABOVE: return "\(a) won't live right above \(b)."
        case .SAME_FLOOR: return "\(a) lives on the same floor as \(b)."
        case .DIFF_FLOOR: return "\(a) won't share a floor with \(b)."
        case .HIGHER: return "\(a) lives higher up than \(b)."
        case .LOWER: return "\(a) lives lower down than \(b)."
        case .ATTR_ADJ: return "\(a) wants a neighbor with \(attr)."
        case .ATTR_NOT_ADJ: return "\(a) wants no \(attr) next door."
        case .ATTR_SAME_FLOOR: return "\(a) wants another \(attr) on the same floor."
        case .EMPTY: return "\(a) wants an empty unit next door."
        }
    }

    static func floorWord(_ f: Int, rows: Int) -> String { f == rows ? "top" : f == 1 ? "ground" : ordinal(f) }

    /// First-person rule card text (design/01 §2).
    public static func ruleCard(_ r: Rule, rows: Int, name: (String) -> String = displayName) -> String {
        let b = r.object.map(name) ?? ""
        let attr = r.attr ?? ""
        switch r.type {
        case .ADJ: return "I want to live next to \(b)."
        case .NOT_ADJ: return "I won't live next to \(b)."
        case .FLOOR:
            return "I live on the \(floorWord(r.floor ?? 1, rows: rows)) floor."
        case .COLUMN: return "I live in the \(ordinal(r.column ?? 1)) unit from the left."
        case .END: return (r.negate ?? false) ? "I don't want an end unit." : "I want an end unit."
        case .DIRECT_ABOVE: return "I live right above \(b)."
        case .DIRECT_BELOW: return "I live right below \(b)."
        case .NOT_DIRECT_ABOVE: return "I won't live right above \(b)."
        case .SAME_FLOOR: return "I live on the same floor as \(b)."
        case .DIFF_FLOOR: return "I won't share a floor with \(b)."
        case .HIGHER: return "I live higher up than \(b)."
        case .LOWER: return "I live lower down than \(b)."
        case .ATTR_ADJ: return "I want a neighbor with \(attr)."
        case .ATTR_NOT_ADJ: return "No \(attr) next to me."
        case .ATTR_SAME_FLOOR: return "I want another \(attr) on my floor."
        case .EMPTY: return "I want an empty unit next to me."
        }
    }

    static func ordinal(_ n: Int) -> String {
        switch n { case 2: return "2nd"; case 3: return "3rd"; default: return "\(n)th" }
    }

    public static func displayName(_ id: String) -> String { id.prefix(1).uppercased() + id.dropFirst() }

    /// Reference English for a sentence.
    public static func english(_ s: HintSentence, name: (String) -> String = displayName) -> String {
        let A = s.residents["A"].map(name) ?? "", B = s.residents["B"].map(name) ?? ""
        let v = s.values
        var text: String
        switch s.key {
        case "hint.t3.T2.naked": text = "Every other unit is taken or ruled out. \(A) must go in \(v["unit"] ?? "")."
        case "hint.t3.T1.last": text = "Only \(v["unit"] ?? "") is left. \(A) goes there."
        case "hint.t3.T2.hidden": text = "Nobody else can live in \(v["unit"] ?? ""). It has to be \(A)."
        case "hint.t3.T3.pair": text = "\(A) and \(B) must take \(v["units"] ?? "") between them, so nobody else can live there."
        case "hint.t3.T4":
            let unit = v["unit"] ?? ""
            let then: String
            switch v["consequence"] {
            case "noUnit": then = "\(s.residents["X"].map(name) ?? "") has nowhere left"
            case "ruleBroken": then = "this can't work: \(v["rule"] ?? "")"
            default: then = "nobody can live in \(v["empty"] ?? "")"
            }
            text = "Suppose \(A) is in \(unit). Then \(then). That's impossible, so \(A) is not in \(unit)."
        default:
            let rule = v["rule"] ?? ""
            if let e = v["emptyUnit"], s.key.hasSuffix(".EMPTY"), (v["units"] ?? "").isEmpty == false, A != "" {
                text = "\(rule) Only \(e) is free next door, so nobody can live in \(e)."
            } else if s.key.hasPrefix("hint.t3.T3"), !B.isEmpty {
                text = "\(rule) \(B) can only be in \(v["otherUnits"] ?? ""). So \(A) can't be in \(v["units"] ?? "")."
            } else if !B.isEmpty {
                text = "\(rule) \(B) is in \(v["otherUnits"] ?? ""), so \(A) can't be in \(v["units"] ?? "")."
            } else {
                text = "\(rule) So \(A) can't be in \(v["units"] ?? "")."
            }
        }
        if let p = s.residents["P"], let u = v["placed"], !s.key.hasPrefix("hint.t3.T2") && s.key != "hint.t3.T1.last" {
            text += " That leaves \(name(p)) only \(u)."
        }
        return text
    }
}
