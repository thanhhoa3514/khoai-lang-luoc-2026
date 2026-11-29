import SwiftUI
import SafariServices
import StoreKit
import AuthenticationServices
import PuzzleCore

struct RootView: View {
    @EnvironmentObject private var store: LevelStore
    @EnvironmentObject private var backend: Backend
    @State private var path: [Int] = []
    @State private var showSettings = false
    @State private var openedFirstLevel = false
    @State private var showDaily = false

    var body: some View {
        NavigationStack(path: $path) {
            LevelListView(path: $path) { showDaily = true }
                .navigationDestination(isPresented: $showDaily) { DailyScreen() }
                .toolbar {
                    Button { showSettings = true } label: { Image(systemName: "gearshape") }
                        .accessibilityLabel("Settings")
                }
                .navigationDestination(for: Int.self) { i in
                    GameView(store: store, index: i) { next in path = [next] }
                        .id(i)
                }
        }
        .environment(\.buildingTheme, backend.theme)
        .sheet(isPresented: $showSettings) { SettingsView() }
        .sheet(item: $backend.paywall) { _ in PaywallView() }
        .onAppear {
            if let ui = UITestConfig.current {
                if !openedFirstLevel, let n = ui.level, n >= 1, n <= store.levels.count { path = [n - 1] }
                openedFirstLevel = true
                return
            }
            // First launch goes straight into L1 (design/03 §1).
            if !openedFirstLevel, store.completed.isEmpty, !store.levels.isEmpty {
                openedFirstLevel = true
                path = [0]
            }
        }
    }
}

/// The player's neighborhood (PRD §3): streets of 10 buildings that light up as they are solved. Neighborhood 1 is
/// streets 1–5 (L1–50), neighborhood 2 starts at L51 (design/01 §4).
struct LevelListView: View {
    @EnvironmentObject private var store: LevelStore
    @Binding var path: [Int]
    let openDaily: () -> Void

    private var next: Int? { store.levels.indices.first { store.isUnlocked($0) && !store.completed.contains(store.levels[$0].id) } }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 24) {
                if let n = next { continueCard(n) }
                // design/01 §6: the Daily opens once the campaign has taught enough (after L12).
                if store.highestCompleted >= 12 { DailyCard(open: openDaily) }
                ForEach(Array(stride(from: 0, to: store.levels.count, by: 10)), id: \.self) { start in
                    let street = start / 10
                    if street % 5 == 0 {
                        Text("Neighborhood \(street / 5 + 1)").font(.title3.bold()).padding(.top, street == 0 ? 0 : 8)
                    }
                    StreetView(street: street, range: start..<min(start + 10, store.levels.count), path: $path)
                }
            }
            .padding()
        }
        .navigationTitle("Good Neighbors")
    }

    private func continueCard(_ i: Int) -> some View {
        Button { path.append(i) } label: {
            HStack(spacing: 12) {
                Image(systemName: "building.2.fill").font(.title2).foregroundStyle(.white)
                    .frame(width: 44, height: 44).background(Circle().fill(Color.accentColor))
                VStack(alignment: .leading, spacing: 2) {
                    Text("Continue").font(.headline)
                    Text("\(store.levels[i].id) · Street \(i / 10 + 1)").font(.subheadline).foregroundStyle(.secondary)
                }
                Spacer()
                Image(systemName: "play.fill").foregroundStyle(Color.accentColor)
            }
            .padding(12)
            .background(RoundedRectangle(cornerRadius: 14).fill(Color.accentColor.opacity(0.12)))
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Continue, \(store.levels[i].id)")
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("continue")
    }
}

private struct StreetView: View {
    @EnvironmentObject private var store: LevelStore
    let street: Int
    let range: Range<Int>
    @Binding var path: [Int]

    var body: some View {
        let done = range.filter { store.completed.contains(store.levels[$0].id) }.count
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text("Street \(street + 1)").font(.headline)
                Spacer()
                Text("\(done)/\(range.count)").font(.subheadline).foregroundStyle(.secondary).monospacedDigit()
            }
            LazyVGrid(columns: Array(repeating: GridItem(.flexible(), spacing: 8), count: 5), alignment: .center, spacing: 12) {
                ForEach(range, id: \.self) { i in
                    BuildingTile(level: store.levels[i], done: store.completed.contains(store.levels[i].id),
                                 open: store.isUnlocked(i)) { path.append(i) }
                }
            }
            // The street itself.
            Capsule().fill(Color.secondary.opacity(0.25)).frame(height: 6).accessibilityHidden(true)
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel("Street \(street + 1), \(done) of \(range.count) done")
    }
}

/// A small building with the level's own floors and units as windows, lit once everyone there is happy.
private struct BuildingTile: View {
    let level: Level
    let done: Bool
    let open: Bool
    let action: () -> Void
    @Environment(\.buildingTheme) private var theme

    var body: some View {
        let rows = level.grid.first ?? 1, cols = level.grid.count > 1 ? level.grid[1] : 1
        let special = (LevelStore.number(level.id) ?? 0) % 10 == 9
        let current = open && !done
        Button(action: action) {
            VStack(spacing: 4) {
                VStack(spacing: 0) {
                    UnevenRoundedRectangle(topLeadingRadius: 6, topTrailingRadius: 6)
                        .fill(open ? theme.roof : Color.gray.opacity(0.5))
                        .frame(height: 7)
                        .padding(.horizontal, 3)
                    VStack(spacing: 3) {
                        ForEach(0..<rows, id: \.self) { _ in
                            HStack(spacing: 3) {
                                ForEach(0..<cols, id: \.self) { _ in
                                    RoundedRectangle(cornerRadius: 1.5)
                                        .fill(done ? theme.light : Color.gray.opacity(open ? 0.35 : 0.2))
                                }
                            }
                        }
                    }
                    .padding(5)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(RoundedRectangle(cornerRadius: 4).fill(done ? theme.roof.opacity(0.25) : Color(.secondarySystemBackground)))
                }
                .frame(height: 56)
                .overlay(alignment: .topTrailing) {
                    if special {
                        Image(systemName: "star.fill").font(.system(size: 10)).foregroundStyle(.orange).offset(x: 3, y: -3)
                    }
                }
                .overlay {
                    if !open { Image(systemName: "lock.fill").font(.footnote).foregroundStyle(.secondary) }
                }
                .overlay {
                    if current { RoundedRectangle(cornerRadius: 6).stroke(Color.accentColor, lineWidth: 2.5).padding(-3) }
                }
                Text(level.id).font(.caption.weight(current ? .bold : .regular)).lineLimit(1).minimumScaleFactor(0.6)
            }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!open)
        .opacity(open ? 1 : 0.55)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(done ? "\(level.id), done" : open ? level.id : "\(level.id), locked")
        .accessibilityAddTraits(.isButton)
    }
}

struct SettingsView: View {
    @EnvironmentObject private var backend: Backend
    @EnvironmentObject private var plus: PlusStore
    @Environment(\.dismiss) private var dismiss
    @State private var page: LegalPage?
    @State private var exportURL: URL?
    @State private var working = false
    @State private var confirmDelete = false
    @State private var error: String?
    @State private var showPaywall = false
    @State private var showShop = false
    @State private var info: String?
    @ObservedObject private var push = Push.shared
    @AppStorage(Sound.enabledKey) private var sound = true
    @AppStorage(Push.enabledKey) private var pushOn = true
    @AppStorage("api.lastError") private var lastError = ""
    @Environment(\.colorScheme) private var scheme

    var body: some View {
        NavigationStack {
            List {
                Section {
                    if backend.appleLinked {
                        Label("Signed in with Apple", systemImage: "checkmark.icloud")
                    } else {
                        SignInWithAppleButton(.signIn) { req in
                            req.requestedScopes = []
                            req.nonce = backend.appleNonceHash
                            if req.nonce == nil { Task { await backend.prepareAppleNonce() } }
                        } onCompletion: { r in Task { await link(r) } }
                            .task { await backend.prepareAppleNonce() }
                            .signInWithAppleButtonStyle(scheme == .dark ? .white : .black)
                            .frame(minHeight: 44)
                    }
                } header: {
                    Text("Account")
                } footer: {
                    Text(backend.appleLinked ? "Your progress and items are saved to your Apple ID."
                         : "Keep your progress and items when you get a new phone. We only use your Apple ID to recognise you.")
                }
                Section("Plus") {
                    if plus.isPlus(backend) {
                        Label("Plus is active", systemImage: "checkmark.seal.fill")
                        Button("Manage subscription") {
                            Task {
                                if let scene = UIApplication.shared.connectedScenes.first as? UIWindowScene {
                                    try? await AppStore.showManageSubscriptions(in: scene)
                                }
                            }
                        }
                    } else if backend.paywallEnabled {
                        Button("Get Good Neighbors Plus") { showPaywall = true }
                    }
                    Button("Restore Purchases") { Task { await plus.restore() } }
                }
                Section("Items") {
                    Button("Shop") { showShop = true }
                }
                Section {
                    Toggle("Sound effects", isOn: $sound)
                    switch push.status {
                    case .authorized, .provisional, .ephemeral:
                        Toggle("Daily reminder", isOn: Binding(get: { pushOn }, set: { v in pushOn = v; Task { await push.setEnabled(v) } }))
                    case .denied:
                        Button("Allow reminders in iOS Settings") {
                            if let u = URL(string: UIApplication.openNotificationSettingsURLString) { UIApplication.shared.open(u) }
                        }
                    default:
                        Button("Turn on daily reminder") { Task { await push.request() } }
                    }
                    if backend.ownedThemes.count > 1 {
                        Picker("Building theme", selection: Binding(get: { backend.theme.id }, set: { backend.equippedTheme = $0 })) {
                            ForEach(backend.ownedThemes) { Text($0.name).tag($0.id) }
                        }
                    }
                } header: {
                    Text("Game")
                } footer: {
                    Text("At most one reminder a day, at 7 pm, and only when today's puzzle is still waiting.")
                }
                Section("About") {
                    Button("Privacy Policy") { page = .privacy }
                    Button("Terms of Use") { page = .terms }
                    Button("Support") { page = .support }
                }
                // "Privacy settings" (CMP) comes with the ads SDK; there is nothing to consent to before that.
                Section {
                    Button("Export my data") { Task { await export() } }
                    if let exportURL {
                        ShareLink(item: exportURL) { Label("Share data file", systemImage: "square.and.arrow.up") }
                    }
                    Button("Delete account", role: .destructive) { confirmDelete = true }
                } header: {
                    Text("Your data")
                } footer: {
                    Text("Deleting removes your progress and items from this device and our servers. Purchases can't be restored to a deleted account. Cancel Plus in Settings → Apple ID → Subscriptions first.")
                }
                Section {
                    Text("Version \(AppConfig.version) (\(AppConfig.build))").foregroundStyle(.secondary)
                    if !lastError.isEmpty {
                        // For bug reports: the backend logs every request under this code.
                        Text("Last error code: \(lastError)").font(.footnote).foregroundStyle(.secondary).textSelection(.enabled)
                    }
                }
            }
            .disabled(working)
            .overlay { if working { ProgressView() } }
            .navigationTitle("Settings")
            .toolbar { Button("Done") { dismiss() } }
            .sheet(item: $page) { SafariView(url: $0.url).ignoresSafeArea() }
            .sheet(isPresented: $showPaywall) { PaywallView() }
            .sheet(isPresented: $showShop) { ShopView() }
            .confirmationDialog("Delete your account?", isPresented: $confirmDelete, titleVisibility: .visible) {
                Button("Delete account", role: .destructive) { Task { await delete() } }
            } message: {
                Text("Your progress and items will be removed for good. This can't be undone.")
            }
            .alert(error ?? "", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
                Button("OK", role: .cancel) {}
            }
            .alert(info ?? "", isPresented: Binding(get: { info != nil }, set: { if !$0 { info = nil } })) {
                Button("OK", role: .cancel) {}
            }
            .task { await push.refreshStatus() }
        }
    }

    private func link(_ result: Result<ASAuthorization, Error>) async {
        switch result {
        case .success(let auth):
            guard let cred = auth.credential as? ASAuthorizationAppleIDCredential,
                  let token = cred.identityToken.flatMap({ String(data: $0, encoding: .utf8) }) else {
                error = "Sign in with Apple didn't work. Please try again."
                return
            }
            working = true
            defer { working = false }
            do {
                try await backend.linkApple(identityToken: token,
                                            authorizationCode: cred.authorizationCode.flatMap { String(data: $0, encoding: .utf8) })
                info = "You're signed in. Your progress is saved to your Apple ID."
            } catch {
                self.error = APIError.describe("Couldn't sign in right now. Check your connection and try again.", error)
            }
        case .failure(let e):
            if (e as? ASAuthorizationError)?.code == .canceled { return }
            error = "Sign in with Apple didn't work. Please try again."
        }
    }

    private func export() async {
        working = true
        defer { working = false }
        do { exportURL = try await backend.exportData() } catch {
            self.error = APIError.describe("Couldn't reach the server. Check your connection and try again.", error)
        }
    }

    private func delete() async {
        working = true
        defer { working = false }
        do {
            try await backend.deleteAccount()
            dismiss()
        } catch {
            self.error = APIError.describe("Couldn't reach the server, so nothing was deleted. Try again when you're online.", error)
        }
    }
}

/// Legal pages open inside the app instead of throwing the player out to Safari.
struct SafariView: UIViewControllerRepresentable {
    let url: URL
    func makeUIViewController(context: Context) -> SFSafariViewController { SFSafariViewController(url: url) }
    func updateUIViewController(_ vc: SFSafariViewController, context: Context) {}
}
