import SwiftUI
import SafariServices
import StoreKit

struct RootView: View {
    @EnvironmentObject private var store: LevelStore
    @EnvironmentObject private var backend: Backend
    @State private var path: [Int] = []
    @State private var showSettings = false
    @State private var openedFirstLevel = false

    var body: some View {
        NavigationStack(path: $path) {
            LevelListView(path: $path)
                .toolbar {
                    Button { showSettings = true } label: { Image(systemName: "gearshape") }
                        .accessibilityLabel("Settings")
                }
                .navigationDestination(for: Int.self) { i in
                    GameView(store: store, index: i) { next in path = [next] }
                        .id(i)
                }
        }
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

struct LevelListView: View {
    @EnvironmentObject private var store: LevelStore
    @Binding var path: [Int]

    var body: some View {
        ScrollView {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 76), spacing: 12)], spacing: 12) {
                ForEach(store.levels.indices, id: \.self) { i in
                    LevelTile(id: store.levels[i].id, done: store.completed.contains(store.levels[i].id),
                              open: store.isUnlocked(i)) { path.append(i) }
                }
            }
            .padding()
        }
        .navigationTitle("Good Neighbors")
    }
}

private struct LevelTile: View {
    let id: String
    let done: Bool
    let open: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(spacing: 4) {
                Image(systemName: done ? "building.2.fill" : open ? "building.2" : "lock.fill")
                    .font(.title2)
                Text(id).font(.headline)
            }
            .frame(maxWidth: .infinity, minHeight: 76)
            .background(RoundedRectangle(cornerRadius: 12).fill(done ? Color.green.opacity(0.2) : Color(.secondarySystemBackground)))
        }
        .buttonStyle(.plain)
        .disabled(!open)
        .opacity(open ? 1 : 0.5)
        .accessibilityLabel(done ? "\(id), done" : open ? id : "\(id), locked")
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

    var body: some View {
        NavigationStack {
            List {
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
        }
    }

    private func export() async {
        working = true
        defer { working = false }
        do { exportURL = try await backend.exportData() } catch { self.error = "Couldn't reach the server. Check your connection and try again." }
    }

    private func delete() async {
        working = true
        defer { working = false }
        do {
            try await backend.deleteAccount()
            dismiss()
        } catch {
            self.error = "Couldn't reach the server, so nothing was deleted. Try again when you're online."
        }
    }
}

/// Legal pages open inside the app instead of throwing the player out to Safari.
struct SafariView: UIViewControllerRepresentable {
    let url: URL
    func makeUIViewController(context: Context) -> SFSafariViewController { SFSafariViewController(url: url) }
    func updateUIViewController(_ vc: SFSafariViewController, context: Context) {}
}
