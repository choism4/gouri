import XCTest

class Rotate: XCTestCase {
    func testBoth() {
        for name in ["probe", "baseline", "scene", "runtime"] {
            let app = XCUIApplication(bundleIdentifier: "org.example." + name)
            XCUIDevice.shared.orientation = .portrait
            if name == "runtime" { app.launchEnvironment["GOURI_RUNTIME_SAMPLE"] = "1" }
            app.launch()
            XCTAssertTrue(app.webViews.firstMatch.waitForExistence(timeout: 30))
            sleep(8)
            capture(name + "-initial")
            XCUIDevice.shared.orientation = .landscapeLeft
            sleep(5)
            // The baseline can retain portrait coordinates in its accessibility frame.
            // compare.py independently requires a landscape report from the page.
            XCTAssertTrue(XCUIDevice.shared.orientation.isLandscape)
            capture(name + "-rotated")
            XCUIDevice.shared.press(.home)
            sleep(4)
            app.activate()
            sleep(6)
            capture(name + "-returned")
            app.terminate()
        }
    }

    // The application goes through its steps alone and then ends itself. run.sh reads what it wrote.
    func testDocument() {
        let app = XCUIApplication(bundleIdentifier: "org.example.document")
        app.launchEnvironment["GOURI_RUNTIME_SAMPLE"] = "document"
        app.launch()
        XCTAssertTrue(app.wait(for: .notRunning, timeout: 120))
    }

    func capture(_ label: String) {
        let attachment = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        attachment.name = label
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
