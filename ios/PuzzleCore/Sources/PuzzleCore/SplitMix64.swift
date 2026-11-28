/// Deterministic RNG shared by the generator on every platform (design/05 §6). Never use SystemRandomNumberGenerator for levels.
public struct SplitMix64: Sendable {
    public private(set) var state: UInt64
    public init(seed: UInt64) { state = seed }

    public mutating func next() -> UInt64 {
        state &+= 0x9E37_79B9_7F4A_7C15
        var z = state
        z = (z ^ (z >> 30)) &* 0xBF58_476D_1CE4_E5B9
        z = (z ^ (z >> 27)) &* 0x94D0_49BB_1331_11EB
        return z ^ (z >> 31)
    }

    /// 0..<n. Plain modulo: the tiny bias is fine and keeps every port identical.
    public mutating func int(below n: Int) -> Int { Int(next() % UInt64(n)) }

    /// Fisher–Yates from the last element down.
    public mutating func shuffle<T>(_ a: inout [T]) {
        guard a.count > 1 else { return }
        for i in stride(from: a.count - 1, to: 0, by: -1) {
            a.swapAt(i, int(below: i + 1))
        }
    }
}
