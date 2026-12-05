import XCTest

/// Moving the TV's focus with the Siri Remote, as a person does: no taps on
/// a TV, only the remote's arrows, OK (select), Menu and Play/Pause. The
/// walkthrough finds an element by its accessibility id and moves the
/// focus to it one press at a time, each press toward where it is on
/// screen from what has the focus now.
extension XCTestCase {
    var remote: XCUIRemote { XCUIRemote.shared }

    /// What has the focus now.
    func focused(_ app: XCUIApplication) -> XCUIElement {
        app.descendants(matching: .any).element(matching: NSPredicate(format: "hasFocus == true"))
    }

    /// Moves the focus to `target`, at most `presses` presses; true once it
    /// has it. Up or down first while the target is in another row, then
    /// left or right.
    @discardableResult
    func focus(_ app: XCUIApplication, _ target: XCUIElement, presses: Int = 40, file: StaticString = #filePath, line: UInt = #line) -> Bool {
        for _ in 0..<presses {
            if target.exists && target.hasFocus { return true }
            let now = focused(app)
            guard now.exists, target.exists else { remote.press(.down); continue }
            // A list's row or a panel's cell can hold the focus for the
            // button inside it: the same place on screen counts (a row,
            // not a whole screen that happens to hold the focus).
            if holds(now, target) { return true }
            let a = now.frame, b = target.frame
            // The system player's scrubber reports the whole screen as
            // what has the focus; its buttons are above it.
            if a.height >= 900 && b.height < 300 {
                remote.press(.up)
                continue
            }
            let dx = b.midX - a.midX, dy = b.midY - a.midY
            if abs(dy) > max(a.height, b.height) / 2 {
                remote.press(dy > 0 ? .down : .up)
            } else {
                remote.press(dx > 0 ? .right : .left)
            }
        }
        let now = focused(app)
        let got = target.exists && (target.hasFocus || (now.exists && holds(now, target)))
        if !got { XCTFail("the focus didn't reach \(target)", file: file, line: line) }
        return got
    }

    /// Whether the focused element is the row around `target`: it covers
    /// the target's middle and is at most a few times its size.
    func holds(_ now: XCUIElement, _ target: XCUIElement) -> Bool {
        let a = now.frame, b = target.frame
        return a.contains(CGPoint(x: b.midX, y: b.midY)) && a.width * a.height <= max(1, b.width * b.height) * 6
    }

    /// Moves the focus to `target` and presses OK on it.
    func choose(_ app: XCUIApplication, _ target: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        if focus(app, target, file: file, line: line) { remote.press(.select) }
    }

    /// A screenshot kept in the test's results under `name` (the run
    /// exports them: ios/scripts/walk-shots.py). A short wait first, so the
    /// pictures on screen have loaded and the focus has settled.
    func shot(_ name: String, wait: Double = 1.5) {
        if wait > 0 { Thread.sleep(forTimeInterval: wait) }
        let a = XCTAttachment(screenshot: XCUIScreen.main.screenshot())
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    /// Waits until `condition` holds, checking twice a second.
    @discardableResult
    func until(_ seconds: Double, _ what: String, file: StaticString = #filePath, line: UInt = #line, _ condition: () -> Bool) -> Bool {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            if condition() { return true }
            Thread.sleep(forTimeInterval: 0.5)
        }
        XCTFail("waited \(Int(seconds)) s: \(what)", file: file, line: line)
        return false
    }
}

/// The server the walkthrough runs against, and calls to it as the test's
/// own phone would make them (entering the TV's code, setting a resume
/// point), with the walkthrough account's device token. Both come from the
/// run's environment (TEST_RUNNER_MN_WALK_SERVER, TEST_RUNNER_MN_WALK_TOKEN,
/// the Apple apps workflow); never in the code.
struct WalkServer {
    let server: String
    let token: String

    static func fromEnvironment() throws -> WalkServer {
        let env = ProcessInfo.processInfo.environment
        guard let s = env["MN_WALK_SERVER"], !s.isEmpty, let t = env["MN_WALK_TOKEN"], !t.isEmpty else {
            throw XCTSkip("no walkthrough server (MN_WALK_SERVER, MN_WALK_TOKEN)")
        }
        return WalkServer(server: s.hasPrefix("https://") ? s : "https://" + s, token: t)
    }

    /// One call; the answer's JSON object, or a failure with the status.
    @discardableResult
    func call(_ method: String, _ path: String, _ body: [String: Any]? = nil) throws -> [String: Any] {
        var req = URLRequest(url: URL(string: server + path)!, timeoutInterval: 30)
        req.httpMethod = method
        req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        req.setValue("movienight", forHTTPHeaderField: "X-Requested-With")
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        if method != "GET" { req.httpBody = try JSONSerialization.data(withJSONObject: body ?? [:]) }
        let done = DispatchSemaphore(value: 0)
        var out: (Data?, URLResponse?, Error?)
        URLSession.shared.dataTask(with: req) { d, r, e in out = (d, r, e); done.signal() }.resume()
        done.wait()
        if let e = out.2 { throw e }
        let status = (out.1 as? HTTPURLResponse)?.statusCode ?? 0
        let json = out.0.flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] } ?? [:]
        guard (200..<300).contains(status) else {
            throw NSError(domain: "walk", code: status, userInfo: [NSLocalizedDescriptionKey: "\(method) \(path): \(status) \(json["detail"] ?? "")"])
        }
        return json
    }
}
