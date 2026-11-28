import Foundation
import CryptoKit
import DeviceCheck

/// Wire types for the Go backend (backend/internal/*). Bodies are camelCase; bootstrap query params are snake_case.
enum Wire {
    struct ErrorBody: Decodable { struct E: Decodable { let code: String; let message: String }; let error: E }
    struct Challenge: Decodable { let challenge: String }
    struct AnonymousRequest: Encodable {
        let deviceId: String, platform: String, appVersion: String, appBuild: Int
        let osVersion: String, countryCode: String?, locale: String, timezone: String
        var attestKeyId: String?, challenge: String?, attestationObject: String?
    }
    struct RefreshRequest: Encodable { let refreshToken: String }
    struct Tokens: Decodable { let accessToken: String; let refreshToken: String; let expiresIn: Int; let userId: UUID }

    struct Progress: Codable {
        var highestLevel: Int = 0
        var levelsCompleted: Int = 0
        var currentStreak: Int = 0
        var maxStreak: Int = 0
        var hintFreeDay: String?
        var hintFreeUsed: Int = 0
        var syncVersion: Int64 = 0
    }
    struct Entitlement: Codable { let key: String; let productId: String; let status: String; let expiresAt: Date? }
    struct ConfigBlock: Decodable {
        let etag: String
        let unchanged: Bool?
        let values: [String: JSONValue]?
        let experiments: [String: String]?
    }
    // Go encodes a nil slice or map as null, so collections decode as optional and default to empty.
    struct Bootstrap: Decodable {
        let progress: Progress
        let wallets: [String: Int]
        let entitlements: [Entitlement]
        let config: ConfigBlock
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: K.self)
            progress = try c.decode(Progress.self, forKey: .progress)
            wallets = try c.decodeIfPresent([String: Int].self, forKey: .wallets) ?? [:]
            entitlements = try c.decodeIfPresent([Entitlement].self, forKey: .entitlements) ?? []
            config = try c.decode(ConfigBlock.self, forKey: .config)
        }
        private enum K: String, CodingKey { case progress, wallets, entitlements, config }
    }
    struct ProgressSync: Encodable { let highestLevel: Int; let levelsCompleted: Int }
    /// One wallet change made offline (design/02 §3). `use`: delta < 0 with a fresh requestId; `reward`: a level gift
    /// from `levels.rewards` (the server swaps in its own idempotent id).
    struct InventoryOp: Codable, Equatable {
        let requestId: String
        let itemType: String
        let delta: Int
        let reason: String
        let levelRef: String?
        let clientCreatedAt: Date
    }
    struct SyncRequest: Encodable { let requestId: String; let tzOffsetMin: Int; let inventoryOps: [InventoryOp]?; let progress: ProgressSync? }
    struct SyncResponse: Decodable {
        let wallets: [String: Int]
        let progress: Progress
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: K.self)
            wallets = try c.decodeIfPresent([String: Int].self, forKey: .wallets) ?? [:]
            progress = try c.decode(Progress.self, forKey: .progress)
        }
        private enum K: String, CodingKey { case wallets, progress }
    }
    struct Conflict: Decodable { let progress: Progress }
    struct VerifyRequest: Encodable { let signedTransaction: String }
    struct VerifyResponse: Decodable {
        let wallets: [String: Int]
        let entitlements: [Entitlement]
        init(from d: Decoder) throws {
            let c = try d.container(keyedBy: K.self)
            wallets = try c.decodeIfPresent([String: Int].self, forKey: .wallets) ?? [:]
            entitlements = try c.decodeIfPresent([Entitlement].self, forKey: .entitlements) ?? []
        }
        private enum K: String, CodingKey { case wallets, entitlements }
    }
}

/// Any JSON value, so remote config can be cached and read without a schema per key.
enum JSONValue: Codable, Hashable {
    case null, bool(Bool), number(Double), string(String), array([JSONValue]), object([String: JSONValue])

    init(from d: Decoder) throws {
        let c = try d.singleValueContainer()
        if c.decodeNil() { self = .null }
        else if let b = try? c.decode(Bool.self) { self = .bool(b) }
        else if let n = try? c.decode(Double.self) { self = .number(n) }
        else if let s = try? c.decode(String.self) { self = .string(s) }
        else if let a = try? c.decode([JSONValue].self) { self = .array(a) }
        else { self = .object(try c.decode([String: JSONValue].self)) }
    }
    func encode(to e: Encoder) throws {
        var c = e.singleValueContainer()
        switch self {
        case .null: try c.encodeNil()
        case .bool(let b): try c.encode(b)
        case .number(let n): try c.encode(n)
        case .string(let s): try c.encode(s)
        case .array(let a): try c.encode(a)
        case .object(let o): try c.encode(o)
        }
    }
    subscript(_ key: String) -> JSONValue? { if case .object(let o) = self { return o[key] } else { return nil } }
    var bool: Bool? { if case .bool(let b) = self { return b } else { return nil } }
    var int: Int? { if case .number(let n) = self { return Int(n) } else { return nil } }
    var string: String? { if case .string(let s) = self { return s } else { return nil } }
    var array: [JSONValue]? { if case .array(let a) = self { return a } else { return nil } }
}

enum APIError: Error {
    case offline
    case server(status: Int, code: String, body: Data)
}

/// HTTP client with anonymous auth. One refresh at a time: two parallel refreshes would reuse the
/// refresh token and the server would revoke the session (`token_reused`).
actor APIClient {
    static let shared = APIClient()

    private let base = AppConfig.api
    private let session: URLSession = {
        let c = URLSessionConfiguration.default
        c.timeoutIntervalForRequest = 15
        c.waitsForConnectivity = false
        return URLSession(configuration: c)
    }()
    private var accessToken: String?
    private var authTask: Task<Void, Error>?
    private(set) var userId: UUID? = Keychain.get("userId").flatMap(UUID.init)

    static let encoder: JSONEncoder = {
        let e = JSONEncoder()
        e.dateEncodingStrategy = .iso8601
        return e
    }()
    static let decoder: JSONDecoder = {
        let d = JSONDecoder()
        // Go writes RFC 3339 with fractional seconds; .iso8601 rejects those.
        let frac = ISO8601DateFormatter()
        frac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let plain = ISO8601DateFormatter()
        d.dateDecodingStrategy = .custom { dec in
            let s = try dec.singleValueContainer().decode(String.self)
            if let t = frac.date(from: s) ?? plain.date(from: s) { return t }
            throw DecodingError.dataCorrupted(.init(codingPath: dec.codingPath, debugDescription: "bad date \(s)"))
        }
        return d
    }()

    /// Stable per install; Keychain keeps it across reinstalls.
    static var deviceId: String {
        if let id = Keychain.get("deviceId") { return id }
        let id = UUID().uuidString
        Keychain.set("deviceId", id)
        return id
    }

    // MARK: Requests

    func get<T: Decodable>(_ path: String, query: [String: String] = [:]) async throws -> T {
        try await send("GET", path, query: query, body: Optional<Int>.none)
    }

    func post<T: Decodable, B: Encodable>(_ path: String, _ body: B) async throws -> T {
        try await send("POST", path, body: body)
    }

    func raw(_ method: String, _ path: String) async throws -> Data {
        try await authed { try await self.request(method, path, query: [:], body: Optional<Int>.none, auth: true) }
    }

    private func send<T: Decodable, B: Encodable>(_ method: String, _ path: String, query: [String: String] = [:], body: B?) async throws -> T {
        let data = try await authed { try await self.request(method, path, query: query, body: body, auth: true) }
        return try Self.decoder.decode(T.self, from: data)
    }

    /// Runs `call`; on an expired or revoked token, re-auths once and retries.
    private func authed(_ call: () async throws -> Data) async throws -> Data {
        if accessToken == nil { try await ensureAuth(force: false) }
        do {
            return try await call()
        } catch APIError.server(status: 401, code: _, body: _) {
            try await ensureAuth(force: true)
            return try await call()
        }
    }

    private func request<B: Encodable>(_ method: String, _ path: String, query: [String: String], body: B?, auth: Bool) async throws -> Data {
        var comps = URLComponents(url: base.appendingPathComponent(path), resolvingAgainstBaseURL: false)!
        if !query.isEmpty { comps.queryItems = query.map { URLQueryItem(name: $0.key, value: $0.value) } }
        var req = URLRequest(url: comps.url!)
        req.httpMethod = method
        if let body {
            req.httpBody = try Self.encoder.encode(body)
            req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        if auth, let accessToken { req.setValue("Bearer \(accessToken)", forHTTPHeaderField: "Authorization") }
        let data: Data, resp: URLResponse
        do { (data, resp) = try await session.data(for: req) } catch { throw APIError.offline }
        let status = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            let code = (try? Self.decoder.decode(Wire.ErrorBody.self, from: data))?.error.code ?? "http_\(status)"
            throw APIError.server(status: status, code: code, body: data)
        }
        return data
    }

    // MARK: Auth

    /// Signs in if needed; used before a purchase so the transaction carries appAccountToken = userId.
    func signedInUserId() async -> UUID? {
        if userId == nil { try? await ensureAuth(force: false) }
        return userId
    }

    private func ensureAuth(force: Bool) async throws {
        if let authTask { return try await authTask.value }
        if !force, accessToken != nil { return }
        let t = Task { try await self.authenticate() }
        authTask = t
        defer { authTask = nil }
        try await t.value
    }

    private func authenticate() async throws {
        if let rt = Keychain.get("refreshToken") {
            do {
                let data = try await request("POST", "v1/auth/refresh", query: [:], body: Wire.RefreshRequest(refreshToken: rt), auth: false)
                return store(try Self.decoder.decode(Wire.Tokens.self, from: data))
            } catch APIError.server(status: let s, code: _, body: _) where s == 401 || s == 403 {
                Keychain.set("refreshToken", nil) // expired, reused or revoked: start again below
            }
        }
        do {
            try await anonymous()
        } catch APIError.server(status: 403, code: "account_inactive", body: _) {
            // The account on this device is being deleted; a new device id gets a fresh account.
            Keychain.set("deviceId", nil)
            try await anonymous()
        }
    }

    private func anonymous() async throws {
        let tz = TimeZone.current
        var body = Wire.AnonymousRequest(
            deviceId: Self.deviceId, platform: "ios", appVersion: AppConfig.version, appBuild: AppConfig.build,
            osVersion: AppConfig.osVersion, countryCode: Locale.current.region?.identifier,
            locale: Locale.current.identifier, timezone: tz.identifier)
        if let att = try? await attest() {
            body.attestKeyId = att.keyId
            body.challenge = att.challenge
            body.attestationObject = att.object
        }
        let data = try await request("POST", "v1/auth/anonymous", query: [:], body: body, auth: false)
        store(try Self.decoder.decode(Wire.Tokens.self, from: data))
    }

    /// App Attest: a fresh key per anonymous call, because a key can be attested only once.
    /// Unsupported on the simulator; the dev backend accepts no attestation (APPLE_ATTEST_REQUIRE=false).
    private func attest() async throws -> (keyId: String, challenge: String, object: String)? {
        let svc = DCAppAttestService.shared
        guard svc.isSupported else { return nil }
        let chData = try await request("GET", "v1/auth/challenge", query: [:], body: Optional<Int>.none, auth: false)
        let ch = try Self.decoder.decode(Wire.Challenge.self, from: chData)
        let keyId = try await svc.generateKey()
        let hash = Data(SHA256.hash(data: Data(ch.challenge.utf8)))
        let obj = try await svc.attestKey(keyId, clientDataHash: hash)
        return (keyId, ch.challenge, obj.base64EncodedString())
    }

    private func store(_ tok: Wire.Tokens) {
        accessToken = tok.accessToken
        userId = tok.userId
        Keychain.set("refreshToken", tok.refreshToken)
        Keychain.set("userId", tok.userId.uuidString)
    }

    /// After account deletion: forget everything so the next call creates a new account.
    func reset() {
        accessToken = nil
        userId = nil
        for k in ["refreshToken", "userId", "deviceId"] { Keychain.set(k, nil) }
    }
}
