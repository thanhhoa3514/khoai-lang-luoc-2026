import Foundation
import XCTest
import PuzzleCore

/// Every level shipped in the app: unique, solvable with T1–T4, hash and difficulty up to date.
final class BundledPackTests: XCTestCase {
    func testCurated001() throws {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Content/curated-001.json")
        let pack = try JSONDecoder().decode(LevelPack.self, from: Data(contentsOf: url))
        XCTAssertEqual(pack.packKey, "curated-001")
        XCTAssertFalse(pack.levels.isEmpty)
        XCTAssertEqual(Set(pack.levels.map(\.id)).count, pack.levels.count, "duplicate level ids")
        for l in pack.levels {
            let r = Validation.check(l)
            XCTAssertTrue(r.ok, "\(l.id): \(r.problems)")
        }
    }
}
