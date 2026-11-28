import XCTest
import PuzzleCore

final class BasicsTests: XCTestCase {
    func testSHA256Vectors() {
        XCTAssertEqual(SHA256.hex([]), "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
        XCTAssertEqual(SHA256.hex(Array("abc".utf8)), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
        let long = Array("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq".utf8)
        XCTAssertEqual(SHA256.hex(long), "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1")
    }

    func testSplitMix64Reference() {
        var r = SplitMix64(seed: 0)
        XCTAssertEqual(r.next(), 0xE220_A839_7B1D_CDAF)
    }

    func testGridLabels() {
        let g = Grid(rows: 3, cols: 4)
        XCTAssertEqual(g.label(g.index(floor: 2, unit: 3)), "2-3")
        XCTAssertEqual(g.neighbors[g.index(floor: 1, unit: 1)].bitIndices, [1])
        XCTAssertEqual(g.neighbors[g.index(floor: 2, unit: 4)].bitIndices, [g.index(floor: 2, unit: 3)])
    }

    func testLevelJSONRoundTrip() throws {
        let json = """
        { "id": "L245", "seed": 912384, "generator_version": "1.3.0", "grid": [3, 4],
          "givens": [{"resident": "dex", "at": [1, 1]}],
          "residents": [{"id": "dex", "attrs": ["musician"]}, {"id": "nora", "attrs": []}],
          "rules": [{"type": "NOT_ADJ", "subject": "nora", "object": "dex"}, {"type": "FLOOR", "subject": "nora", "floor": 3}],
          "difficulty": {"score": 52.5, "tmax": "T3", "steps": 14, "by_technique": {"T1": 6, "T2": 5, "T3": 3, "T4": 0}},
          "solution_hash": "sha256:00" }
        """
        let l = try JSONDecoder().decode(Level.self, from: Data(json.utf8))
        XCTAssertEqual(l.generatorVersion, "1.3.0")
        XCTAssertEqual(l.rules[1].floor, 3)
        XCTAssertEqual(l.difficulty?.byTechnique["T3"], 3)
        let again = try JSONDecoder().decode(Level.self, from: JSONEncoder().encode(l))
        XCTAssertEqual(again, l)
    }
}
