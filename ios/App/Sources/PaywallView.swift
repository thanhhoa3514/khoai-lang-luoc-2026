import SwiftUI
import StoreKit

/// Plus paywall (design/02 §6). Apple 3.1.2: price, period, trial, renewal terms, Terms and Privacy links, restore.
struct PaywallView: View {
    @EnvironmentObject private var plus: PlusStore
    @EnvironmentObject private var backend: Backend
    @Environment(\.dismiss) private var dismiss
    @State private var page: LegalPage?
    /// Apple gives one free trial per subscription group; don't promise it to someone who already used it.
    @State private var trialEligible = false

    private struct Benefit: Identifiable { let icon: String; let text: String; var id: String { text } }
    private let benefits = [
        Benefit(icon: "nosign", text: "No ads between levels"),
        Benefit(icon: "lightbulb.fill", text: "Unlimited step-by-step explanations"),
        Benefit(icon: "lightbulb", text: "Unlimited first hints"),
        Benefit(icon: "calendar", text: "Every past Daily puzzle"),
        Benefit(icon: "gift.fill", text: "5 Smart Pencils + 5 Mistake Checks every month"),
    ]

    @State private var loadFailed = false

    private func load() async {
        loadFailed = false
        await plus.loadProducts()
        loadFailed = plus.products.isEmpty
    }

    @ViewBuilder private var footerLinks: some View {
        Group {
            Button("Restore Purchases") { Task { await plus.restore() } }
            Button("Terms") { page = .terms }
            Button("Privacy") { page = .privacy }
        }
        .frame(minHeight: 44)
        .contentShape(Rectangle())
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(spacing: 20) {
                    Image(systemName: "building.2.crop.circle.fill").font(.system(size: 64)).foregroundStyle(.orange)
                    Text("Good Neighbors Plus").font(.title.bold())
                    VStack(alignment: .leading, spacing: 12) {
                        ForEach(benefits) { b in Label(b.text, systemImage: b.icon) }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    if plus.isPlus(backend) {
                        Label("You have Plus. Thank you!", systemImage: "checkmark.seal.fill").font(.headline).foregroundStyle(.green)
                    } else if plus.products.isEmpty {
                        if loadFailed {
                            VStack(spacing: 8) {
                                Text("Couldn't load prices. Check your connection.").font(.callout).foregroundStyle(.secondary)
                                Button("Try Again") { Task { await load() } }.buttonStyle(.borderedProminent)
                            }
                        } else {
                            ProgressView().task { await load() }
                        }
                    } else {
                        ForEach(plus.products, id: \.id) { p in productButton(p) }
                    }
                    Text("Plus renews automatically until you cancel. Your Apple ID is charged within 24 hours before each renewal. Cancel anytime in Settings → Apple ID → Subscriptions. Ads you choose to watch for a hint are not removed.")
                        .font(.footnote).foregroundStyle(.secondary).multilineTextAlignment(.center)
                    ViewThatFits {
                        HStack(spacing: 20) { footerLinks }
                        VStack(spacing: 4) { footerLinks }
                    }
                    .font(.footnote)
                }
                .padding()
            }
            .disabled(plus.busy)
            .task(id: plus.products.count) {
                if let s = plus.products.first?.subscription { trialEligible = await s.isEligibleForIntroOffer }
            }
            .toolbar { Button("Close") { dismiss() } }
            .sheet(item: $page) { SafariView(url: $0.url).ignoresSafeArea() }
            .alert(plus.message ?? "", isPresented: Binding(get: { plus.message != nil }, set: { if !$0 { plus.message = nil } })) {
                Button("OK", role: .cancel) {}
            }
        }
    }

    private func productButton(_ p: Product) -> some View {
        let yearly = p.subscription?.subscriptionPeriod.unit == .year
        let trial = trialEligible && p.subscription?.introductoryOffer?.paymentMode == .freeTrial
        return Button { Task { await plus.buy(p) } } label: {
            VStack(spacing: 2) {
                Text(trial ? "Try 7 days free" : (yearly ? "Yearly" : "Monthly")).font(.headline)
                Text(trial ? "then \(p.displayPrice) per year" : "\(p.displayPrice) per \(yearly ? "year" : "month")").font(.subheadline)
            }
            .frame(maxWidth: .infinity)
            .padding(.vertical, 6)
        }
        .buttonStyle(.borderedProminent)
        .tint(yearly ? .orange : .gray)
    }
}

enum LegalPage: String, Identifiable {
    case privacy, terms, support
    var id: String { rawValue }
    var url: URL { AppConfig.api.appendingPathComponent(rawValue) }
}
