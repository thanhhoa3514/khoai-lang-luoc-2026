import Foundation
#if canImport(FirebaseCore)
import FirebaseCore
import FirebaseAnalytics
#endif

/// Event names and params from design/07 §1. Without the Firebase SDK (or without GoogleService-Info.plist)
/// events are dropped, so CI and forks build and run without it.
enum Analytics {
    private static var enabled = false

    static func configure() {
        #if canImport(FirebaseCore)
        guard Bundle.main.path(forResource: "GoogleService-Info", ofType: "plist") != nil else { return }
        FirebaseApp.configure()
        enabled = true
        #endif
    }

    static func log(_ name: String, _ params: [String: Any] = [:]) {
        #if canImport(FirebaseCore)
        guard enabled else { return }
        FirebaseAnalytics.Analytics.logEvent(name, parameters: params)
        #endif
    }
}
