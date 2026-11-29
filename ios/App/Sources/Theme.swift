import SwiftUI

/// Building themes: cosmetic `building_theme` (db/db-design.md §6), never gameplay (PRD §3). The catalog lives in the app;
/// the server only says which ones the player owns (bootstrap `cosmetics`).
struct BuildingTheme: Identifiable, Equatable {
    let id: String
    let name: String
    /// Behind the units.
    let wall: Color
    /// Windows of a happy building.
    let light: Color
    /// Roof on the street map.
    let roof: Color

    static let classic = BuildingTheme(id: "classic", name: "Classic", wall: .brown.opacity(0.15), light: .yellow, roof: .brown)
    static let all: [BuildingTheme] = [
        classic,
        // Gift for finishing neighborhood 1 (L50, design/01 §4, design/02 §8 `levels.rewards`).
        BuildingTheme(id: "theme_neighborhood_1", name: "Sunset Street", wall: Color(red: 0.95, green: 0.55, blue: 0.4).opacity(0.22),
                      light: Color(red: 1, green: 0.72, blue: 0.35), roof: Color(red: 0.78, green: 0.33, blue: 0.27)),
        // Paid theme from `billing.catalog` (not on sale yet); shown only when owned.
        BuildingTheme(id: "cozy", name: "Cozy", wall: Color(red: 0.55, green: 0.7, blue: 0.5).opacity(0.22),
                      light: Color(red: 1, green: 0.85, blue: 0.55), roof: Color(red: 0.36, green: 0.5, blue: 0.33)),
    ]

    static func find(_ id: String?) -> BuildingTheme? { all.first { $0.id == id } }

    /// Theme gift for a level, from remote config `levels.rewards.byLevel` (default: L50 → theme_neighborhood_1).
    static func reward(_ level: String, config: JSONValue?) -> BuildingTheme? {
        if let byLevel = config?["byLevel"] {
            guard let e = byLevel[level], e["cosmeticType"]?.string == "building_theme" else { return nil }
            return find(e["cosmeticId"]?.string)
        }
        return level == "L50" ? find("theme_neighborhood_1") : nil
    }
}

private struct ThemeKey: EnvironmentKey { static let defaultValue = BuildingTheme.classic }

extension EnvironmentValues {
    var buildingTheme: BuildingTheme {
        get { self[ThemeKey.self] }
        set { self[ThemeKey.self] = newValue }
    }
}
