import UIKit
import UserNotifications

/// Daily reminders (design/06 §5: 19:00 local, only when the Daily is not done; the server sends them via APNs).
/// iOS asks once. design/03 §2 puts the ask right after the first Daily; until the Daily screen exists the only entry
/// is Settings, so nobody is asked out of the blue. Never in UI tests (a system alert would cover the screenshots).
@MainActor
final class Push: ObservableObject {
    static let shared = Push()
    static let enabledKey = "push.enabled"

    @Published private(set) var status: UNAuthorizationStatus = .notDetermined

    func refreshStatus() async {
        status = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus
    }

    /// Asks iOS; logs `push_prompt_result` (design/07 §1).
    @discardableResult
    func request() async -> Bool {
        guard UITestConfig.current == nil else { return false }
        let granted = (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])) ?? false
        Analytics.log("push_prompt_result", ["result": granted ? "allow" : "deny"])
        UserDefaults.standard.set(granted, forKey: Self.enabledKey)
        await refreshStatus()
        if granted { UIApplication.shared.registerForRemoteNotifications() } else { await send(token: nil, enabled: false) }
        return granted
    }

    /// The player's own switch in Settings; iOS permission stays as it is.
    func setEnabled(_ on: Bool) async {
        UserDefaults.standard.set(on, forKey: Self.enabledKey)
        if on { UIApplication.shared.registerForRemoteNotifications() } else { await send(token: nil, enabled: false) }
    }

    /// Every launch with permission: APNs tokens change after a restore or reinstall.
    func registerIfAllowed() async {
        guard UITestConfig.current == nil else { return }
        await refreshStatus()
        if status == .authorized, UserDefaults.standard.object(forKey: Self.enabledKey) as? Bool ?? true {
            UIApplication.shared.registerForRemoteNotifications()
        }
    }

    func registered(_ token: Data) {
        let hex = token.map { String(format: "%02x", $0) }.joined()
        let on = UserDefaults.standard.object(forKey: Self.enabledKey) as? Bool ?? true
        Task { await send(token: hex, enabled: on) }
    }

    /// PUT /v1/device. Offline it is simply tried again on the next launch.
    private func send(token: String?, enabled: Bool) async {
        let body = Wire.DeviceUpdate(pushToken: token, pushEnabled: enabled, timezone: TimeZone.current.identifier,
                                     appVersion: AppConfig.version, appBuild: AppConfig.build)
        _ = try? await APIClient.shared.put("v1/device", body) as JSONValue
    }
}

final class AppDelegate: NSObject, UIApplicationDelegate {
    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        Task { @MainActor in Push.shared.registered(deviceToken) }
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {}
}
