import SwiftUI
import StoreKit

/// Item shop (design/02 §5). Opened only by the player (an item button at 0, or Settings), never by itself.
struct ShopView: View {
    @EnvironmentObject private var plus: PlusStore
    @EnvironmentObject private var backend: Backend
    @Environment(\.dismiss) private var dismiss
    @State private var loaded = false
    @State private var showPlus = false

    var body: some View {
        NavigationStack {
            List {
                Section("Your items") {
                    ForEach([Item.checkMistakes, .smartPencil, .hint]) { item in
                        LabeledContent { Text("\(backend.balance(item))").monospacedDigit() } label: {
                            Label(item.plural, systemImage: item.symbol)
                        }
                    }
                }
                Section {
                    if plus.shopProducts.isEmpty {
                        Text(loaded ? "No packs for sale yet. You'll get more items as gifts along the way." : "Loading…").foregroundStyle(.secondary)
                    }
                    ForEach(plus.shopProducts, id: \.id) { p in
                        Button { Task { await plus.buy(p) } } label: {
                            HStack {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(p.displayName).font(.headline)
                                    Text(p.description).font(.footnote).foregroundStyle(.secondary)
                                }
                                Spacer()
                                Text(p.displayPrice).bold()
                            }
                        }
                        .foregroundStyle(.primary)
                    }
                } header: {
                    Text("Packs")
                } footer: {
                    Text("Every level can be solved without items. Undo is always free.")
                }
                if backend.paywallEnabled && !plus.isPlus(backend) {
                    Section {
                        Button("Plus: 5 Smart Pencils + 5 Mistake Checks every month") { showPlus = true }
                    }
                }
            }
            .disabled(plus.busy)
            .navigationTitle("Shop")
            .toolbar { Button("Done") { dismiss() } }
            .task {
                await plus.loadShop(backend.config)
                loaded = true
            }
            .sheet(isPresented: $showPlus) { PaywallView() }
            .alert(plus.message ?? "", isPresented: Binding(get: { plus.message != nil }, set: { if !$0 { plus.message = nil } })) {
                Button("OK", role: .cancel) {}
            }
        }
    }
}
