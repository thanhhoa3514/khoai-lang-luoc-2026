import Foundation
import StoreKit

/// StoreKit 2 for Plus and the item packs (design/02 §0, §5). The server is the source of truth (/v1/billing/verify and the
/// App Store webhook); the local entitlement keeps Plus working offline.
@MainActor
final class PlusStore: ObservableObject {
    static let productIDs = [AppConfig.bundleID + ".plus.yearly", AppConfig.bundleID + ".plus.monthly"]

    @Published private(set) var products: [Product] = []
    /// Consumable packs, in the order of remote config `shop.products`.
    @Published private(set) var shopProducts: [Product] = []
    @Published private(set) var activeLocally = false
    @Published private(set) var busy = false
    @Published var message: String?

    private var updates: Task<Void, Never>?
    private weak var backend: Backend?

    func start(_ backend: Backend) {
        self.backend = backend
        guard updates == nil else { return }
        // Renewals, Ask to Buy, purchases made on another device or in the App Store.
        updates = Task { [weak self] in
            for await result in Transaction.updates { await self?.handle(result) }
        }
        Task {
            await loadProducts()
            await refreshEntitlement()
            for await result in Transaction.unfinished { await handle(result) }
        }
    }

    func isPlus(_ backend: Backend) -> Bool { activeLocally || backend.hasPlusOnServer }

    func loadProducts() async {
        let p = (try? await Product.products(for: Self.productIDs)) ?? []
        products = p.sorted { Self.productIDs.firstIndex(of: $0.id)! < Self.productIDs.firstIndex(of: $1.id)! }
    }

    /// Remote config `shop.products`: product id suffixes to sell. Default none: while hints are free and skips start at
    /// L61, every pack would mostly sell things the player can't use yet (design/02 §2). Turn on `toolkit` with them.
    func loadShop(_ config: [String: JSONValue]) async {
        let suffixes = config["shop.products"]?.array?.compactMap(\.string) ?? []
        let ids = suffixes.map { AppConfig.bundleID + "." + $0 }
        let p = (try? await Product.products(for: ids)) ?? []
        shopProducts = p.filter { $0.type == .consumable }.sorted { ids.firstIndex(of: $0.id)! < ids.firstIndex(of: $1.id)! }
    }

    func refreshEntitlement() async {
        var active = false
        for await r in Transaction.currentEntitlements {
            if case .verified(let t) = r, Self.productIDs.contains(t.productID), t.revocationDate == nil { active = true }
        }
        activeLocally = active
    }

    func buy(_ product: Product) async {
        busy = true
        defer { busy = false }
        // appAccountToken = userId lets the server and the App Store webhook tie the subscription to this player.
        guard let uid = await APIClient.shared.signedInUserId() else {
            message = "Couldn't reach the server. Check your connection and try again."
            return
        }
        do {
            switch try await product.purchase(options: [.appAccountToken(uid)]) {
            case .success(let r): await handle(r)
            case .pending: message = "Waiting for approval. Plus turns on as soon as it's approved."
            case .userCancelled: break
            @unknown default: break
            }
        } catch {
            message = "The purchase didn't go through. You haven't been charged."
        }
    }

    func restore() async {
        busy = true
        defer { busy = false }
        try? await AppStore.sync()
        await refreshEntitlement()
        for await r in Transaction.currentEntitlements { await verify(r) }
        await backend?.refresh()
        message = activeLocally ? "Plus restored." : "No Plus subscription found for this Apple ID."
    }

    /// Finish only once the server has the transaction (or rejected it for good). Offline, it stays unfinished and
    /// `Transaction.unfinished` retries it on the next launch; local Plus works meanwhile.
    private func handle(_ result: VerificationResult<Transaction>) async {
        guard case .verified(let t) = result else { return }
        await refreshEntitlement()
        if await verify(result) {
            await t.finish()
            if t.productType == .consumable { message = "Your items have been added." }
        } else if t.productType == .consumable {
            // Items come from the server; offline they arrive on the next launch.
            message = "Purchase received. Your items will appear once you're back online."
        }
    }

    /// true when the server answered: applied, or a definitive 4xx (wrong account, revoked, unknown product).
    @discardableResult
    private func verify(_ result: VerificationResult<Transaction>) async -> Bool {
        do {
            let r: Wire.VerifyResponse = try await APIClient.shared.post("v1/billing/verify", Wire.VerifyRequest(signedTransaction: result.jwsRepresentation))
            backend?.applyVerify(r)
            return true
        } catch APIError.server(status: let status, code: _, body: _) where (400..<500).contains(status) && status != 401 && status != 429 {
            return true
        } catch {
            return false
        }
    }
}
