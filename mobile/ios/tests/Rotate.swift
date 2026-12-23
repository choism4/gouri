import XCTest

class Rotate: XCTestCase {
    func testBoth() {
        for name in ["probe", "baseline"] {
            let app = XCUIApplication(bundleIdentifier: "org.example." + name)
            XCUIDevice.shared.orientation = .portrait
            app.launch()
            XCTAssertTrue(app.webViews.firstMatch.waitForExistence(timeout: 30))
            sleep(8)
            capture(name + "-initial")
            XCUIDevice.shared.orientation = .landscapeLeft
            sleep(5)
            XCTAssertGreaterThan(app.frame.width, app.frame.height)
            capture(name + "-rotated")
            XCUIDevice.shared.press(.home)
            sleep(4)
            app.activate()
            sleep(6)
            capture(name + "-returned")
            app.terminate()
        }
    }

    func capture(_ label: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = label
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
