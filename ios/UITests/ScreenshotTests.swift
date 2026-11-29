import XCTest

/// Screenshots of every main screen in light, dark and large text, plus Apple's accessibility audit
/// (contrast, clipped text, small hit areas, missing labels). Nothing here fails on looks: CI uploads the
/// pictures and audit reports as the `screenshots` artifact for review. Failures mean a screen didn't open.
final class ScreenshotTests: XCTestCase {
    private let variants: [(name: String, args: [String])] = [("light", []), ("dark", ["-uiDark"]), ("large", ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityL"])]

    override func setUp() {
        continueAfterFailure = true
    }

    // MARK: Screens

    func testHome() {
        each(["-uiCompleted", "12"]) { app, tag in
            XCTAssert(app.navigationBars["Good Neighbors"].waitForExistence(timeout: 10))
            shot(app, "home", tag)
            audit(app, "home", tag)
        }
    }

    /// Neighborhood 1 finished: lit streets, the L50 theme on the buildings, neighborhood 2 below.
    func testHomeNeighborhood() {
        each(["-uiCompleted", "50"]) { app, tag in
            XCTAssert(app.navigationBars["Good Neighbors"].waitForExistence(timeout: 10))
            app.swipeUp()
            app.swipeUp()
            shot(app, "home-50", tag)
        }
    }

    /// L18: free notes. Pick a resident, turn notes on, cross out two empty units.
    func testNotes() {
        each(["-uiCompleted", "17", "-uiLevel", "18"]) { app, tag in
            let notes = app.buttons["notes"]
            XCTAssert(notes.waitForExistence(timeout: 10))
            app.buttons.matching(NSPredicate(format: "label ENDSWITH ', waiting'")).firstMatch.tap()
            notes.tap()
            let empty = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Unit' AND label ENDSWITH ', empty'"))
            for _ in 0..<2 where empty.firstMatch.exists { empty.firstMatch.tap() }
            XCTAssertGreaterThan(app.buttons.matching(NSPredicate(format: "label ENDSWITH ', crossed out'")).count, 0)
            shot(app, "L18-notes", tag)
            audit(app, "L18-notes", tag)
        }
    }

    func testFirstLevel() {
        each(["-uiLevel", "1"]) { app, tag in
            XCTAssert(app.navigationBars["L1"].waitForExistence(timeout: 10))
            sleep(2) // let the guide hand move
            shot(app, "L1", tag)
            audit(app, "L1", tag)
        }
    }

    func testHintExplanation() {
        each(["-uiCompleted", "21", "-uiLevel", "22"]) { app, tag in
            let hint = app.buttons["Hint"]
            XCTAssert(hint.waitForExistence(timeout: 10))
            hint.tap()
            hint.tap()
            shot(app, "L22-hint-tier3", tag)
            audit(app, "L22-hint", tag)
            // Longer explanations come 2 sentences a page; Next is free and lights the units of that page.
            let next = app.buttons["hint.next"]
            if next.waitForExistence(timeout: 2) {
                next.tap()
                shot(app, "L22-hint-tier3-page2", tag)
            }
        }
    }

    /// Daily from the home card: an almost solved board, hint to tier 2, last move, result with the share card.
    func testDaily() {
        each(["-uiCompleted", "30", "-uiDaily", "26", "-uiAlmostSolved"]) { app, tag in
            let card = app.buttons["daily"]
            XCTAssert(card.waitForExistence(timeout: 10))
            shot(app, "home-daily", tag)
            card.tap()
            let hint = app.buttons["Hint"]
            XCTAssert(hint.waitForExistence(timeout: 10))
            shot(app, "daily", tag)
            audit(app, "daily", tag)
            for _ in 0..<3 { hint.tap() }
            app.buttons.matching(NSPredicate(format: "label ENDSWITH ', waiting'")).firstMatch.tap()
            app.buttons.matching(NSPredicate(format: "label ENDSWITH ', suggested'")).firstMatch.tap()
            XCTAssert(app.buttons["daily.share"].waitForExistence(timeout: 8))
            sleep(1)
            shot(app, "daily-result", tag)
            audit(app, "daily-result", tag)
        }
    }

    /// A solved Daily stays locked: the card says so and opens the result, not the puzzle.
    func testDailyDone() {
        each(["-uiCompleted", "30", "-uiDaily", "26", "-uiDailyDone"]) { app, tag in
            let card = app.buttons["daily"]
            XCTAssert(card.waitForExistence(timeout: 10))
            card.tap()
            XCTAssert(app.buttons["daily.share"].waitForExistence(timeout: 5))
            shot(app, "daily-locked", tag)
        }
    }

    func testItemsAndPencil() {
        each(["-uiCompleted", "44", "-uiLevel", "45", "-uiWallet", "check_mistakes:2,smart_pencil:2,hint:3"]) { app, tag in
            XCTAssert(app.navigationBars["L45"].waitForExistence(timeout: 10))
            shot(app, "L45-4x4-items", tag)
            let waiting = app.buttons.matching(NSPredicate(format: "label ENDSWITH ', waiting'")).firstMatch
            if waiting.waitForExistence(timeout: 5) {
                waiting.tap()
                let pencil = app.buttons["item.smart_pencil"]
                if pencil.exists && pencil.isEnabled { pencil.tap() }
                shot(app, "L45-pencil", tag)
            }
            audit(app, "L45", tag)
        }
    }

    func testOutOfItemsOpensShop() {
        each(["-uiCompleted", "35", "-uiLevel", "36"]) { app, tag in
            let check = app.buttons["item.check_mistakes"]
            XCTAssert(check.waitForExistence(timeout: 10))
            XCTAssertEqual(check.label, "Mistake Check, 0 left")
            shot(app, "L36-items-empty", tag)
            check.tap()
            XCTAssert(app.navigationBars["Shop"].waitForExistence(timeout: 5))
            shot(app, "shop-from-game", tag)
            audit(app, "shop", tag)
        }
    }

    func testLargestGrid() {
        each(["-uiCompleted", "58", "-uiLevel", "59"]) { app, tag in
            XCTAssert(app.navigationBars["L59"].waitForExistence(timeout: 10))
            shot(app, "L59-4x5", tag)
            audit(app, "L59", tag)
        }
    }

    /// L30: hint up to tier 2, make the last move, see the win banner with the Mistake Check gift.
    func testWinWithGift() {
        each(["-uiCompleted", "29", "-uiLevel", "30", "-uiAlmostSolved"]) { app, tag in
            let hint = app.buttons["Hint"]
            XCTAssert(hint.waitForExistence(timeout: 10))
            for _ in 0..<3 { hint.tap() }
            shot(app, "L30-hint-tier2", tag)
            app.buttons.matching(NSPredicate(format: "label ENDSWITH ', waiting'")).firstMatch.tap()
            app.buttons.matching(NSPredicate(format: "label ENDSWITH ', suggested'")).firstMatch.tap()
            XCTAssert(app.staticTexts["Everyone is happy!"].waitForExistence(timeout: 6))
            sleep(1)
            shot(app, "L30-win-gift", tag)
            audit(app, "L30-win", tag)
        }
    }

    func testSettingsAndShop() {
        each(["-uiCompleted", "5"]) { app, tag in
            let gear = app.buttons["Settings"]
            XCTAssert(gear.waitForExistence(timeout: 10))
            gear.tap()
            XCTAssert(app.navigationBars["Settings"].waitForExistence(timeout: 5))
            shot(app, "settings", tag)
            audit(app, "settings", tag)
            // Settings is longer now (Account, Game sections): scroll until Delete account is on screen.
            let delete = app.buttons["Delete account"].firstMatch
            for _ in 0..<6 where !(delete.exists && delete.isHittable) { app.swipeUp() }
            shot(app, "settings-bottom", tag)
            delete.tap()
            sleep(1)
            shot(app, "settings-delete-confirm", tag)
        }
    }

    func testPaywall() {
        each(["-uiCompleted", "50", "-uiPaywall"]) { app, tag in
            XCTAssert(app.staticTexts["Good Neighbors Plus"].waitForExistence(timeout: 10))
            shot(app, "paywall", tag)
            audit(app, "paywall", tag)
        }
    }

    // MARK: Helpers

    private func each(_ args: [String], _ body: (XCUIApplication, String) -> Void) {
        for v in variants {
            let app = XCUIApplication()
            app.launchArguments = ["-uiTest"] + args + v.args
            app.launch()
            body(app, v.name)
            app.terminate()
        }
    }

    private var device: String {
        ProcessInfo.processInfo.environment["SIMULATOR_DEVICE_NAME"] ?? "device"
    }

    private func shot(_ app: XCUIApplication, _ screen: String, _ tag: String) {
        let a = XCTAttachment(screenshot: app.screenshot())
        a.name = "\(device) · \(screen) · \(tag)"
        a.lifetime = .keepAlways
        add(a)
    }

    /// Records every issue as a text attachment and lets the test pass; the report is read with the screenshots.
    private func audit(_ app: XCUIApplication, _ screen: String, _ tag: String) {
        var lines: [String] = []
        do {
            try app.performAccessibilityAudit { issue in
                lines.append("[\(issue.auditType)] \(issue.compactDescription) | \(issue.element?.label ?? "-") | \(issue.detailedDescription)")
                return true
            }
        } catch {
            lines.append("audit error: \(error)")
        }
        let a = XCTAttachment(string: lines.isEmpty ? "no issues" : lines.joined(separator: "\n"))
        a.name = "\(device) · audit · \(screen) · \(tag)"
        a.lifetime = .keepAlways
        add(a)
    }
}
