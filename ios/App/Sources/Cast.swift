import SwiftUI

enum Mood: Hashable {
    /// In the tray.
    case waiting
    /// Placed; their rules are not all settled yet, or they have none.
    case idle
    case happy
    case upset
}

/// The 12 named residents and the extras used from L41 (design/04). Unknown ids fall back to a palette colour and no lines.
enum Cast {
    enum Line: Hashable { case happy, upset, waiting, win }

    struct Member {
        let color: Color
        /// Signature item, so residents differ without relying on colour.
        let symbol: String
        /// Localisation keys will be npc.<id>.<state> (design/04 §2); English for now.
        let lines: [Line: String]
    }

    static let members: [String: Member] = [
        "mabel": Member(color: hex(0xC9725B), symbol: "cup.and.saucer.fill", lines: [.happy: "The cats approve!", .upset: "Where's June?", .waiting: "Room for three cats?", .win: "Tea for everyone!"]),
        "june": Member(color: hex(0x8E7CC3), symbol: "eyeglasses", lines: [.happy: "Next to Mabel. Perfect.", .upset: "I'm too far away!", .waiting: "Somewhere cozy, please.", .win: "Lovely building, dear."]),
        "dex": Member(color: hex(0xE0703A), symbol: "music.note", lines: [.happy: "Let's rock, neighbor!", .upset: "Hey, I'm nice!", .waiting: "Got soundproof walls?", .win: "Drum solo!"]),
        "nora": Member(color: hex(0x4A6FA5), symbol: "book.closed.fill", lines: [.happy: "Finally. Silence.", .upset: "Is that drumming?", .waiting: "Quiet place, please.", .win: "Chapter one, done."]),
        "boris": Member(color: hex(0xC94444), symbol: "dumbbell.fill", lines: [.happy: "Stairs = free gym!", .upset: "Too low. Too easy.", .waiting: "Highest floor available?", .win: "Victory push-ups!"]),
        "priya": Member(color: hex(0x4E9F5B), symbol: "leaf.fill", lines: [.happy: "My plants love it.", .upset: "No sun here!", .waiting: "Corner unit, maybe?", .win: "Everything's blooming!"]),
        "gus": Member(color: hex(0x9C6B3C), symbol: "flame.fill", lines: [.happy: "Burgers on me!", .upset: "Nobody likes smoke?", .waiting: "Balcony with grill?", .win: "BBQ party tonight!"]),
        "rosa": Member(color: hex(0xD9779C), symbol: "birthday.cake.fill", lines: [.happy: "Fresh bread, next door!", .upset: "June's on another floor!", .waiting: "Early riser here.", .win: "Cake for all!"]),
        "theo": Member(color: hex(0x3E8E9E), symbol: "moon.zzz.fill", lines: [.happy: "Sleep, finally.", .upset: "Five more minutes...", .waiting: "Somewhere dark, please.", .win: "Shift's over!"]),
        "walt": Member(color: hex(0x2F3E75), symbol: "star.fill", lines: [.happy: "Clear view of Jupiter!", .upset: "Leaves on my telescope!", .waiting: "Up high, please.", .win: "Stars are out!"]),
        "felix": Member(color: hex(0x7B4FC9), symbol: "headphones", lines: [.happy: "Let's jam tonight!", .upset: "Where's the music?", .waiting: "Party floor?", .win: "Everybody dance!"]),
        "bea": Member(color: hex(0xC8962A), symbol: "pawprint.fill", lines: [.happy: "Biscuit has friends!", .upset: "Biscuit is lonely.", .waiting: "Dogs allowed, right?", .win: "Walkies for everyone!"]),
        // Extras from L41 (design/04 §4): name and icon, no lines.
        "kai": Member(color: hex(0x6D8B3A), symbol: "tennisball.fill", lines: [:]),
        "ada": Member(color: hex(0xB0508A), symbol: "guitars.fill", lines: [:]),
        "ben": Member(color: hex(0xA65E2E), symbol: "frying.pan.fill", lines: [:]),
        "cleo": Member(color: hex(0x5C6B7A), symbol: "fish.fill", lines: [:]),
        "omar": Member(color: hex(0x2E7D6B), symbol: "stethoscope", lines: [:]),
        "ivy": Member(color: hex(0x7A9E3B), symbol: "camera.macro", lines: [:]),
        "lena": Member(color: hex(0x8A5A44), symbol: "books.vertical.fill", lines: [:]),
        "sam": Member(color: hex(0xD0603A), symbol: "figure.run", lines: [:]),
    ]

    /// Icons for attributes that rules can name. `pet` has none: the cat or dog icon already says it.
    static func attrSymbol(_ attr: String) -> String? {
        switch attr {
        case "cat": return "cat.fill"
        case "dog": return "dog.fill"
        case "musician": return "music.mic"
        case "chef": return "fork.knife"
        case "nurse": return "cross.case.fill"
        default: return nil
        }
    }

    static func color(_ id: String) -> Color { members[id]?.color ?? Palette.color(for: id) }
    static func symbol(_ id: String) -> String? { members[id]?.symbol }
    static func line(_ id: String, _ line: Line) -> String? { members[id]?.lines[line] }

    private static func hex(_ v: Int) -> Color {
        Color(red: Double((v >> 16) & 0xFF) / 255, green: Double((v >> 8) & 0xFF) / 255, blue: Double(v & 0xFF) / 255)
    }
}

enum Palette {
    static let colors: [Color] = [.orange, .teal, .purple, .pink, .indigo, .green, .brown, .blue, .red, .mint, .cyan, .yellow]
    static func color(for id: String) -> Color {
        colors[id.unicodeScalars.reduce(0) { ($0 &* 31 &+ Int($1.value)) & 0xFFFF } % colors.count]
    }
}

/// Drawn face, so mood never depends on colour alone (design/03 §5).
struct FaceView: View {
    let mood: Mood

    var body: some View {
        Canvas { ctx, size in
            let w = size.width, h = size.height
            let eye = w * 0.13
            for x in [w * 0.3, w * 0.7] {
                ctx.fill(Path(ellipseIn: CGRect(x: x - eye / 2, y: h * 0.28, width: eye, height: eye)), with: .color(.white))
            }
            var p = Path()
            let l = w * 0.28, r = w * 0.72, y = h * 0.66
            switch mood {
            case .happy:
                p.move(to: CGPoint(x: l, y: y))
                p.addQuadCurve(to: CGPoint(x: r, y: y), control: CGPoint(x: w / 2, y: y + h * 0.24))
            case .upset:
                p.move(to: CGPoint(x: l, y: y + h * 0.1))
                p.addQuadCurve(to: CGPoint(x: r, y: y + h * 0.1), control: CGPoint(x: w / 2, y: y - h * 0.14))
            case .idle, .waiting:
                p.move(to: CGPoint(x: l + w * 0.06, y: y + h * 0.04))
                p.addLine(to: CGPoint(x: r - w * 0.06, y: y + h * 0.04))
            }
            ctx.stroke(p, with: .color(.white), style: StrokeStyle(lineWidth: max(2, w * 0.09), lineCap: .round))
        }
        .accessibilityHidden(true)
    }
}
