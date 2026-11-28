/// A building: `rows` floors (floor 1 = ground) by `cols` units. Unit index = (floor-1)*cols + (unit-1).
public struct Grid: Hashable, Sendable {
    public let rows: Int
    public let cols: Int
    /// Horizontal neighbors only (design/01 §10).
    public let neighbors: [UInt64]
    public let floorMasks: [UInt64]

    public init(rows: Int, cols: Int) {
        precondition(rows >= 1 && cols >= 1 && rows * cols <= 64, "grid too large")
        self.rows = rows
        self.cols = cols
        var n = [UInt64](repeating: 0, count: rows * cols)
        for i in 0..<(rows * cols) {
            let c = i % cols
            if c > 0 { n[i] |= bit(i - 1) }
            if c < cols - 1 { n[i] |= bit(i + 1) }
        }
        neighbors = n
        floorMasks = (0..<rows).map { f in
            var m: UInt64 = 0
            for c in 0..<cols { m |= bit(f * cols + c) }
            return m
        }
    }

    public var count: Int { rows * cols }
    public var all: UInt64 { count == 64 ? ~0 : (UInt64(1) << UInt64(count)) - 1 }

    public func index(floor: Int, unit: Int) -> Int { (floor - 1) * cols + (unit - 1) }
    public func floor(of i: Int) -> Int { i / cols + 1 }
    public func unit(of i: Int) -> Int { i % cols + 1 }
    /// "2-3" = floor 2, unit 3 (design/05 §5).
    public func label(_ i: Int) -> String { "\(floor(of: i))-\(unit(of: i))" }
    public func labels(_ mask: UInt64) -> String { mask.bitIndices.map(label).joined(separator: ", ") }
    public func floorMask(ofUnit i: Int) -> UInt64 { floorMasks[i / cols] }
    public func contains(floor: Int, unit: Int) -> Bool { (1...rows).contains(floor) && (1...cols).contains(unit) }
}

@inline(__always) public func bit(_ i: Int) -> UInt64 { UInt64(1) << UInt64(i) }

public extension UInt64 {
    var bitIndices: [Int] {
        var out: [Int] = []
        var m = self
        while m != 0 {
            out.append(m.trailingZeroBitCount)
            m &= m - 1
        }
        return out
    }
    var bitCount: Int { nonzeroBitCount }
    var lowestBit: Int { trailingZeroBitCount }
}
