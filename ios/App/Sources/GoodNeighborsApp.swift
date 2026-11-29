import SwiftUI

@main
struct GoodNeighborsApp: App {
    @StateObject private var store: LevelStore
    @StateObject private var backend: Backend
    @StateObject private var plus = PlusStore()
    @StateObject private var daily: DailyStore
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @Environment(\.scenePhase) private var phase
    private let ui = UITestConfig.current

    init() {
        let d = UITestConfig.current?.defaults ?? .standard
        let s = LevelStore(defaults: d), b = Backend(defaults: d), dl = DailyStore(defaults: d)
        // Before the first view: GameView reads the saved board when it is created.
        UITestConfig.current?.apply(store: s, backend: b, daily: dl)
        _store = StateObject(wrappedValue: s)
        _backend = StateObject(wrappedValue: b)
        _daily = StateObject(wrappedValue: dl)
        if UITestConfig.current == nil { Analytics.configure() }
    }

    var body: some Scene {
        WindowGroup {
            RootView()
                .environmentObject(store)
                .environmentObject(backend)
                .environmentObject(plus)
                .environmentObject(daily)
                .modifier(UITestAppearance(ui: ui))
                .task {
                    backend.attach(store, daily: daily)
                    if ui != nil { return }
                    plus.start(backend)
                    await backend.refresh()
                    await Push.shared.registerIfAllowed()
                }
        }
        .onChange(of: phase) { _, p in
            if p == .active, ui == nil { Task { await backend.refresh() } }
        }
    }
}

enum AppConfig {
    /// GN_API_BASE_URL build setting via Info.plist: localhost for Debug (deploy/ stack), the API domain for Release.
    static let api: URL = {
        let s = Bundle.main.object(forInfoDictionaryKey: "GNApiBaseURL") as? String ?? ""
        return URL(string: s.isEmpty ? "http://localhost:8080" : s)!
    }()
    static let bundleID = Bundle.main.bundleIdentifier ?? "com.goodneighbors.app"
    static var version: String {
        Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String ?? "?"
    }
    static var build: Int {
        Int(Bundle.main.infoDictionary?["CFBundleVersion"] as? String ?? "") ?? 1
    }
    static var osVersion: String {
        let v = ProcessInfo.processInfo.operatingSystemVersion
        return "\(v.majorVersion).\(v.minorVersion).\(v.patchVersion)"
    }
}

/// Only the UI tests change appearance; otherwise the player's own settings apply untouched.
private struct UITestAppearance: ViewModifier {
    let ui: UITestConfig?
    func body(content: Content) -> some View {
        if let ui {
            // Text size comes from -UIPreferredContentSizeCategoryName (set by the tests) so sheets scale too.
            content.preferredColorScheme(ui.dark ? .dark : .light)
        } else {
            content
        }
    }
}
