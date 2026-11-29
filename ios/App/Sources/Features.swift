import Foundation

/// What the game screen shows at each level (design/03 §3, design/02 §1). Level number comes from the id ("L12" → 12).
/// Timings are hypotheses; they move to remote config `ftue.auto_hint_seconds` with the A/B in design/03 §6.
struct Features: Equatable {
    enum AutoHint: Equatable {
        case none
        /// The hint button glows after this many idle seconds (L3).
        case pulse(Double)
        /// Tier 1 lights up by itself after this many idle seconds (L4–10).
        case show(Double)
    }

    let number: Int
    /// The Daily (design/06 §1, design/01 §6): every tool the campaign has taught, notes always on, no pencil, no skip,
    /// no level captions or auto-hints. `number` stays high so the campaign thresholds read "open".
    let daily: Bool

    init(levelID: String) {
        number = Int(levelID.drop(while: { !$0.isNumber })) ?? 999
        daily = false
        highest = 0
    }

    /// Never parse a Daily id ("daily-2026-11-29") as a level number: it would read as level 2026.
    /// `highest`: campaign level reached, so Mistake Check shows only after its L30 gift (no empty button → Shop).
    static func forDaily(highest: Int) -> Features { Features(number: 999, daily: true, highest: highest) }

    private let highest: Int

    private init(number: Int, daily: Bool, highest: Int) {
        self.number = number
        self.daily = daily
        self.highest = highest
    }

    var hintButton: Bool { number >= 3 }
    var undo: Bool { number >= 7 }
    /// `check_mistakes`: the gift comes with solving L30 (the server grants level gifts only once the level is done),
    /// so the button appears from L31 with 2 in the wallet instead of opening the shop on the intro level.
    var check: Bool { daily ? highest >= 30 : number > 30 }
    /// `smart_pencil`: same, gift at L40, button from L41 (design/02 §2).
    var pencil: Bool { !daily && number > 40 }
    /// Order of reveals on repeated taps of the hint button: tier 1, then 3 (taught), then 2 (told).
    var hintTiers: [Int] {
        if number < 3 { return [] }
        if number < 15 { return [1] }
        if number < 22 { return [1, 2] }
        return [1, 3, 2]
    }
    /// Free manual notes ("can't live here" crosses), from L18 for T2 on bigger grids (design/01 §1).
    var notes: Bool { number >= 18 }
    /// L1: a hand shows every move, and only the target unit lights up.
    var guideEveryMove: Bool { number == 1 }
    /// L2: after this many moves that upset someone, the right unit blinks.
    var nudgeAfterWrongMoves: Int? { number == 2 ? 2 : nil }
    var autoHint: AutoHint {
        switch number {
        case 3: return .pulse(8)
        case 4, 5: return .show(12)
        case 6...8: return .show(15)
        case 9, 10: return .show(20)
        default: return .none
        }
    }
    /// Attribute icons on residents, from the first `ATTR_*` level (design/01 §2).
    var attrIcons: Bool { number >= 35 }
    /// Level 9 of every street is the special building (design/01 §3.2).
    var special: Bool { !daily && number % 10 == 9 }
    /// At most one short line per screen in L1–10 (design/03 §3).
    var caption: String? {
        switch number {
        case 1: return "Drag Mabel next to June."
        case 7: return "Undo is free. Use it anytime."
        case 18: return "New: Notes. Cross out units someone can't live in."
        default: return nil
        }
    }
}
