import SwiftUI

@main
struct GoodNeighborsApp: App {
    @StateObject private var store = LevelStore()

    var body: some Scene {
        WindowGroup {
            RootView().environmentObject(store)
        }
    }
}

enum AppConfig {
    /// Backend that serves /privacy, /terms, /support (design/08). Placeholder until the API domain is fixed.
    static let api = URL(string: "https://api.example.com")!
    static var version: String {
        Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "?"
    }
}
