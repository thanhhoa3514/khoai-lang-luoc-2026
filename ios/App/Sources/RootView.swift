import SwiftUI
import SafariServices

struct RootView: View {
    @EnvironmentObject private var store: LevelStore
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
        .onAppear {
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
    private struct Page: Identifiable {
        let id: String
        var url: URL { AppConfig.api.appendingPathComponent(id) }
    }

    @Environment(\.dismiss) private var dismiss
    @State private var page: Page?

    var body: some View {
        NavigationStack {
            List {
                // Export my data / Delete account come with the backend wiring (/v1 auth), design/08 §0.
                Section("About") {
                    Button("Privacy Policy") { page = Page(id: "privacy") }
                    Button("Terms of Use") { page = Page(id: "terms") }
                    Button("Support") { page = Page(id: "support") }
                }
                Section {
                    Text("Version \(AppConfig.version)").foregroundStyle(.secondary)
                }
            }
            .navigationTitle("Settings")
            .toolbar {
                Button("Done") { dismiss() }
            }
            .sheet(item: $page) { p in
                SafariView(url: p.url).ignoresSafeArea()
            }
        }
    }
}

/// Legal pages open inside the app instead of throwing the player out to Safari.
struct SafariView: UIViewControllerRepresentable {
    let url: URL
    func makeUIViewController(context: Context) -> SFSafariViewController { SFSafariViewController(url: url) }
    func updateUIViewController(_ vc: SFSafariViewController, context: Context) {}
}
