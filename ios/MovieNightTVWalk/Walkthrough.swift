import XCTest

/// The Apple TV app walked with the remote on an Apple TV simulator,
/// against a real Movie Night server, as the walkthrough's household (a
/// temporary account with the profiles "Grown-up", PIN 1234, and "Kid":
/// mobile/scripts/ios-family.sh with FAMILY_USER). Every screen gets a
/// screenshot (tv-NN-name); the checks are the ones a person makes by
/// looking: the code signs the TV in, the PIN lets the profile in, the
/// film plays and moves, the remote's right arrow jumps ahead, a subtitle
/// found online shows and moves with the delay, and an episode's credits
/// bring Up next, which runs into the next season's first episode. Search
/// is timed (test6SearchTiming), and a described plot gets the AI's best
/// guess (test7BestGuess).
///
/// Run by the Apple apps workflow on GitHub (apple.yml, the job tv-walk);
/// the tests run in their names' order, each from a fresh launch.
final class Walkthrough: XCTestCase {
    private var app: XCUIApplication!
    private var walk: WalkServer!

    /// The film of the player's checks: The Martian, from the library (an
    /// MKV with DTS: HLS, the picture copied and the sound converted).
    private let film = "The Martian"
    /// The show of the Up next check: its season 1 ends with episode 8 and
    /// season 2 is in the library too.
    private let show = (id: 11204, name: "The Sketch Show", lastOfSeason: 8)

    override func setUpWithError() throws {
        continueAfterFailure = true
        walk = try WalkServer.fromEnvironment()
        app = XCUIApplication()
        app.launchEnvironment["MN_E2E_SERVER"] = walk.server
    }

    // ------------------------------------------------------------ store

    /// The App Store's Apple TV screenshots (1920x1080), against the
    /// made-up catalogue (mobile/store-demo: invented titles and art, as
    /// App Review asks after the 4.1(a) rejection), never the real
    /// library. Runs only when the walkthrough's server is that catalogue
    /// (scripts/tv-walk.sh with TV_WALK_STORE=1); skipped otherwise.
    func test0StoreShots() throws {
        guard walk.server.hasSuffix("/store-demo") else { throw XCTSkip("not the made-up catalogue") }
        app.launchEnvironment["MN_E2E_RESET"] = "1"
        app.launchEnvironment["MN_E2E_TOKEN"] = walk.token
        app.launch()
        XCTAssertTrue(app.tabBars.firstMatch.waitForExistence(timeout: 30), "Home didn't open")
        shot("store-01-home", wait: 6)
        remote.press(.down)
        remote.press(.down)
        remote.press(.right)
        shot("store-02-home-rows", wait: 4)
        tab("Movies")
        remote.press(.down)
        shot("store-03-movies", wait: 5)

        // A film: Search, its page, a person from its cast.
        search("space")
        shot("store-04-search", wait: 4)
        openFirst("The Space Between Lighthouses")
        XCTAssertTrue(app.staticTexts["title-name"].waitForExistence(timeout: 30), "the film's page didn't open")
        shot("store-05-title", wait: 5)
        let person = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'person-'")).firstMatch
        if person.waitForExistence(timeout: 10) {
            choose(app, person)
            XCTAssertTrue(app.staticTexts["person-name"].waitForExistence(timeout: 30), "the person's page didn't open")
            shot("store-06-person", wait: 4)
            remote.press(.menu)
        }

        // A show and its season.
        search("space")
        openFirst("Spaceport Nine")
        XCTAssertTrue(app.staticTexts["title-name"].waitForExistence(timeout: 30), "the show's page didn't open")
        shot("store-07-show", wait: 5)
        choose(app, app.buttons["season-1"])
        XCTAssertTrue(app.staticTexts["season-name"].waitForExistence(timeout: 30), "the season didn't open")
        shot("store-08-season", wait: 4)

        tab("My Lists")
        remote.press(.down)
        shot("store-09-lists", wait: 5)
        tab("Sam")
        XCTAssertTrue(app.staticTexts["profile-name"].waitForExistence(timeout: 20), "the profile didn't open")
        shot("store-10-profile", wait: 4)
    }

    // ------------------------------------------------------------ App Review

    /// What App Review does with the TV, on the real server as its review
    /// account: the password sign-in (not the code), a public-domain film
    /// opened from Search, Play, the position moving, the remote's right
    /// arrow jumping ahead. Runs only with the review account's sign-in in
    /// the run (scripts/tv-walk.sh with TV_WALK_REVIEW=1); skipped otherwise.
    func test8ReviewerPlay() throws {
        let env = ProcessInfo.processInfo.environment
        guard let user = env["MN_WALK_REVIEW_USER"], !user.isEmpty,
              let password = env["MN_WALK_REVIEW_PASSWORD"], !password.isEmpty else {
            throw XCTSkip("no review account in this run")
        }
        app.launchEnvironment["MN_E2E_RESET"] = "1"
        app.launch()
        XCTAssertTrue(app.buttons["use-password"].waitForExistence(timeout: 30), "no Use a Password")
        choose(app, app.buttons["use-password"])
        let name = app.textFields["tv-username"]
        XCTAssertTrue(name.waitForExistence(timeout: 10), "no username field")
        shot("review-01-password", wait: 1)
        // Each field opens tvOS's full-screen keyboard: the words typed
        // there, then its own Next or Done button (a typed return does
        // nothing there).
        choose(app, name)
        Thread.sleep(forTimeInterval: 1.5)
        app.typeText(user)
        keyboardDone()
        let secret = app.secureTextFields["tv-password"]
        XCTAssertTrue(secret.waitForExistence(timeout: 10), "no password field")
        if !keyboardUp() { choose(app, secret); Thread.sleep(forTimeInterval: 1.5) }
        app.typeText(password)
        keyboardDone()
        Thread.sleep(forTimeInterval: 2)
        if !app.tabBars.firstMatch.exists && app.buttons["password-submit"].exists { choose(app, app.buttons["password-submit"]) }
        if !app.tabBars.firstMatch.waitForExistence(timeout: 40) { dump("review-signin") }
        XCTAssertTrue(app.tabBars.firstMatch.exists, "the password sign-in didn't reach Home")
        shot("review-02-home", wait: 4)

        search("Nosferatu")
        openFirst("Nosferatu")
        XCTAssertTrue(app.staticTexts["title-name"].waitForExistence(timeout: 30), "the film's page didn't open")
        shot("review-03-title", wait: 3)
        let over = app.buttons["title-start-over"]
        choose(app, over.waitForExistence(timeout: 10) ? over : app.buttons["title-play"])
        let exact = app.staticTexts["player-exact"]
        XCTAssertTrue(exact.waitForExistence(timeout: 60), "the player didn't open")
        until(60, "the film started") { seconds(exact) > 2 }
        let a = seconds(exact)
        Thread.sleep(forTimeInterval: 5)
        XCTAssertGreaterThan(seconds(exact), a + 3, "the position didn't move")
        shot("review-04-playing", wait: 0)
        Thread.sleep(forTimeInterval: 6)
        let b = seconds(exact)
        remote.press(.right)
        Thread.sleep(forTimeInterval: 2)
        let jumped = seconds(exact) - b
        XCTAssertTrue((9...16).contains(jumped), "right arrow moved \(jumped) s, not about 10 + 2")
        shot("review-05-seeked", wait: 0.5)
    }

    // ------------------------------------------------------------ signing in

    /// A new TV: the address, the code (entered here as a phone enters
    /// it), "Who's watching?", the PIN pad, Home.
    func test1SignInWithACode() throws {
        app.launchEnvironment["MN_E2E_RESET"] = "1"
        app.launch()
        // The address is known (the test's, as one typed before), so the
        // code shows first; Change Address goes back to the address.
        XCTAssertTrue(app.buttons["change-address"].waitForExistence(timeout: 30))
        choose(app, app.buttons["change-address"])
        XCTAssertTrue(app.buttons["address-next"].waitForExistence(timeout: 10))
        shot("tv-01-address")
        choose(app, app.buttons["address-next"])
        let code = app.staticTexts["tv-code"]
        XCTAssertTrue(code.waitForExistence(timeout: 30), "no sign-in code")
        shot("tv-02-code")
        try walk.call("POST", "/api/v1/me/devices/pair", ["code": code.label])
        XCTAssertTrue(app.buttons["profile-Grown-up"].waitForExistence(timeout: 30), "the TV didn't sign in")
        shot("tv-03-who")
        choose(app, app.buttons["profile-Grown-up"])
        XCTAssertTrue(app.buttons["pin-1"].waitForExistence(timeout: 10))
        shot("tv-04-pin")
        // A wrong PIN first: it says so and empties the pad.
        for d in ["9", "9", "9", "9"] { choose(app, app.buttons["pin-\(d)"]) }
        until(10, "the wrong PIN refused") { app.staticTexts["pin-message"].label != "Enter PIN" }
        shot("tv-05-pin-wrong", wait: 0.5)
        for d in ["1", "2", "3", "4"] { choose(app, app.buttons["pin-\(d)"]) }
        XCTAssertTrue(app.staticTexts["spotlight"].waitForExistence(timeout: 30) || app.tabBars.firstMatch.waitForExistence(timeout: 5), "Home didn't open")
        shot("tv-06-home", wait: 4)
    }

    // ------------------------------------------------------------ the pages

    func test2Pages() throws {
        enter()
        // Down into the rows: the spotlight follows the focus.
        remote.press(.down)
        remote.press(.down)
        shot("tv-07-home-rows", wait: 3)
        remote.press(.right)
        remote.press(.right)
        shot("tv-08-home-spotlight", wait: 2)

        // Movies and Shows: each the person's own Home rows for that tab
        // (as the website's and the Android TV's Movies and Shows tabs),
        // Browse by genre above the rows, and a row's See all. Browse
        // first: it is at the top, where the focus comes back to.
        for (name, n) in [("Movies", "09"), ("Shows", "10")] {
            let page = name.lowercased()
            tab(name)
            shot("tv-\(n)-\(page)", wait: 4)
            XCTAssertTrue(app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'poster-'")).firstMatch
                .waitForExistence(timeout: 30), "no titles on \(name)")
            choose(app, app.buttons["browse-all"])
            XCTAssertTrue(app.staticTexts["browse-title"].waitForExistence(timeout: 20), "Browse didn't open on \(name)")
            shot("tv-\(n)b-\(page)-browse", wait: 4)
            remote.press(.menu)
            Thread.sleep(forTimeInterval: 1.5)
            // Down from Browse past Featured into the tab's own rows.
            remote.press(.down)
            remote.press(.down)
            shot("tv-\(n)c-\(page)-rows", wait: 3)
            if seeAll() {
                shot("tv-\(n)d-\(page)-see-all", wait: 4)
                remote.press(.menu)
            } else {
                XCTFail("no row with See all on \(name)")
            }
        }

        tab("My Lists")
        shot("tv-11-lists", wait: 4)

        tab("Grown-up")
        XCTAssertTrue(app.staticTexts["profile-name"].waitForExistence(timeout: 20))
        shot("tv-12-profile", wait: 3)

        // A title from Search, its page, the Watchlist button, a person.
        search(film)
        shot("tv-13-search", wait: 3)
        openFirst(film)
        XCTAssertTrue(app.staticTexts["title-name"].waitForExistence(timeout: 30))
        shot("tv-14-title", wait: 3)
        let watchlist = app.buttons["title-watchlist"]
        let before = watchlist.value as? String
        choose(app, watchlist)
        until(10, "Watchlist changed") { (watchlist.value as? String) != before }
        shot("tv-15-watchlist", wait: 1)
        choose(app, watchlist) // back as it was
        let person = app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'person-'")).firstMatch
        if person.waitForExistence(timeout: 10) {
            choose(app, person)
            XCTAssertTrue(app.staticTexts["person-name"].waitForExistence(timeout: 30))
            shot("tv-16-person", wait: 3)
            remote.press(.menu)
        }

        // A show's season page.
        search(show.name)
        openFirst(show.name)
        XCTAssertTrue(app.staticTexts["title-name"].waitForExistence(timeout: 30))
        shot("tv-17-show", wait: 3)
        choose(app, app.buttons["season-1"])
        XCTAssertTrue(app.staticTexts["season-name"].waitForExistence(timeout: 30))
        shot("tv-18-season", wait: 3)
    }

    // ------------------------------------------------------------ the player

    func test3Player() throws {
        enter()
        search(film)
        openFirst(film)
        // Start Over, so the subtitle check lands on the film's dialogue.
        let over = app.buttons["title-start-over"]
        let play = over.waitForExistence(timeout: 15) ? over : app.buttons["title-play"]
        choose(app, play)
        let exact = app.staticTexts["player-exact"]
        XCTAssertTrue(exact.waitForExistence(timeout: 60), "the player didn't open")
        // It plays: the position moves.
        until(60, "the film started") { seconds(exact) > 2 }
        let a = seconds(exact)
        Thread.sleep(forTimeInterval: 5)
        XCTAssertGreaterThan(seconds(exact), a + 3, "the position didn't move")
        shot("tv-20-playing", wait: 0)

        // Right on the remote: 10 seconds ahead, once the controls the
        // start showed have faded (with them up, right moves the scrubber).
        Thread.sleep(forTimeInterval: 6)
        let b = seconds(exact)
        remote.press(.right)
        Thread.sleep(forTimeInterval: 2)
        let jumped = seconds(exact) - b
        XCTAssertTrue((9...16).contains(jumped), "right arrow moved \(jumped) s, not about 10 + 2")
        shot("tv-21-controls", wait: 0.5)

        // Subtitles: the transport bar's own menu, then Download Subtitles.
        // First the controls the jump showed fade away.
        Thread.sleep(forTimeInterval: 6)
        openMenu("Subtitles")
        shot("tv-22-subtitles-menu", wait: 1)
        let download = control("Download Subtitles")
        XCTAssertTrue(download.waitForExistence(timeout: 5), "no Download Subtitles in the Subtitles menu")
        if download.exists {
            chooseInMenu(fromBottom: 0)
            let result = app.buttons["sub-result"].firstMatch
            XCTAssertTrue(result.waitForExistence(timeout: 60), "no subtitles found")
            shot("tv-23-subtitle-results", wait: 1)
            choose(app, result)
            until(30, "the sheet closed") { !app.buttons["sub-result"].firstMatch.exists }
            keepPlaying(exact)
            until(240, "a subtitle line on screen") { !app.staticTexts["player-cue-text"].label.isEmpty }
            shot("tv-24-subtitle-shown", wait: 0)

            // The delay: its submenu, +0.5 s, then +0.1 s from it again.
            let before = Double(app.staticTexts["player-delay"].label) ?? 0
            openMenu("Subtitles")
            chooseInMenu(fromBottom: 1)   // Delay, above Download Subtitles
            chooseInMenu(fromBottom: 1)   // +0.5 s, above +1.0 s (no Reset at 0)
            openMenu("Subtitles")
            chooseInMenu(fromBottom: 1)   // Delay
            chooseInMenu(fromBottom: 3)   // +0.1 s, above +0.5 s, +1.0 s and Reset
            until(5, "the delay is +0.6 s") { abs((Double(app.staticTexts["player-delay"].label) ?? 0) - before - 0.6) < 0.05 }
            openMenu("Subtitles")
            shot("tv-25-delay", wait: 0.5)
            let shown = menuWords(app.staticTexts["player-delay"].label)
            XCTAssertTrue(app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", shown)).firstMatch.exists,
                          "the Delay menu doesn't show \(shown)")
            remote.press(.menu)
            Thread.sleep(forTimeInterval: 1)
            keepPlaying(exact)

            // Removed again, for everyone: the household's titles as they were.
            openMenu("Subtitles")
            chooseInMenu(fromBottom: 0)
            let remove = app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Remove'")).firstMatch
            XCTAssertTrue(remove.waitForExistence(timeout: 30), "no Remove for the subtitle found online")
            choose(app, remove)
            until(15, "the subtitle removed") { !remove.exists }
            remote.press(.menu)
            shot("tv-26-subtitle-removed", wait: 2)
        }

        // The info panel (swipe down: the title, the plot, the chapters, Details).
        if exact.exists {
            remote.press(.select)
            Thread.sleep(forTimeInterval: 1)
            remote.press(.down)
            shot("tv-27-info", wait: 2)
            dump("tv-27-info-tree")
        }

        // Menu leaves the player: the title's page again. One press at a
        // time, never one more than it takes (a press too many on the
        // title page would go on to the tab bar).
        for _ in 0..<4 where exact.exists {
            remote.press(.menu)
            Thread.sleep(forTimeInterval: 1.5)
        }
        XCTAssertTrue(app.staticTexts["title-name"].waitForExistence(timeout: 10), "Menu didn't leave the player")
        shot("tv-28-back-to-title", wait: 2)
    }

    // ------------------------------------------------------------ up next

    /// The last episode of season 1, from 80 s before its end (its resume
    /// point is set first, as another player would leave it): the Up next
    /// card at the credits counts down, and season 2's first episode starts.
    func test4UpNext() throws {
        try setResume(show.id, season: 1, episode: show.lastOfSeason, secondsBeforeEnd: 80)
        enter()
        search(show.name)
        openFirst(show.name)
        choose(app, app.buttons["season-1"])
        XCTAssertTrue(app.staticTexts["season-name"].waitForExistence(timeout: 30))
        choose(app, app.buttons["episode-\(show.lastOfSeason)"])
        let card = app.staticTexts["upnext-countdown"]
        XCTAssertTrue(app.staticTexts["player-exact"].waitForExistence(timeout: 60), "the player didn't open")
        // It resumed near the end (where the resume point was left).
        until(20, "playing near the end") { seconds(app.staticTexts["player-exact"]) > 600 }
        until(150, "the Up next card (at \(seconds(app.staticTexts["player-exact"])) s)") { !card.label.isEmpty }
        shot("tv-30-up-next", wait: 1)
        // The card's own words; its buttons (Play Next Episode, Cancel) are
        // the player's contextual buttons, which tvOS keeps out of the
        // accessibility tree: the screenshot shows them.
        XCTAssertTrue(app.staticTexts["upnext-card"].exists, "no Up next card")
        until(60, "season 2's first episode playing") { app.staticTexts["player-episode"].label == "S2E1" }
        shot("tv-31-next-episode", wait: 4)
        remote.press(.menu)
        remote.press(.menu)
    }

    // ------------------------------------------------------------ watched

    /// What the walk watched, from Profile: Recently Watched and its See
    /// all (the films and the episodes, an episode under its show).
    func test5Watched() throws {
        enter()
        tab("Grown-up")
        XCTAssertTrue(app.staticTexts["profile-name"].waitForExistence(timeout: 20))
        shot("tv-32-profile-watched", wait: 3)
        let all = app.buttons["see-all-history"]
        XCTAssertTrue(all.waitForExistence(timeout: 10), "no Recently Watched row")
        choose(app, all)
        XCTAssertTrue(app.staticTexts["Watched"].waitForExistence(timeout: 20), "the Watched page didn't open")
        shot("tv-33-watched", wait: 3)
    }

    // ------------------------------------------------------------ search's speed

    /// How long Search takes to show its results, with the best guess and
    /// without it, in turns in one run (same simulator, same network): ten
    /// launches, every other one with MN_E2E_NO_GUESS=1 (the test build
    /// then never asks for the guess, as before it existed). Each launch
    /// searches two titles and two described plots, 2.5 s apart once the
    /// results show (so a guess is often still being asked when the next
    /// search goes). The test build's readout has each search's
    /// milliseconds from asking to the results being shown; they go to the
    /// log as "mn-search-timing guess=on|off words=ms" lines.
    func test6SearchTiming() throws {
        for round in 0..<10 {
            let guess = round % 2 == 1
            app.launchEnvironment["MN_E2E_NO_GUESS"] = guess ? "0" : "1"
            enter()
            tab("Search")
            remote.press(.down)
            Thread.sleep(forTimeInterval: 1)
            let field = app.searchFields.firstMatch
            XCTAssertTrue(field.waitForExistence(timeout: 10), "no search field")
            let readout = app.staticTexts["search-timing"]
            for words in ["martian", "astronaut stranded on mars grows potatoes", "the office", "kids with a treasure map save their homes"] {
                let before = readout.exists ? readout.label : ""
                if let old = field.value as? String, !old.isEmpty, old != field.placeholderValue {
                    field.typeText(String(repeating: "\u{8}", count: old.count))
                }
                field.typeText(words)
                // Done when the newest entry is these words' (typing may
                // have searched part of them on the way).
                until(30, "results for \(words)") {
                    readout.label != before && (readout.label.split(separator: ";").last?.hasPrefix("\(words)=") ?? false)
                }
                Thread.sleep(forTimeInterval: 2.5)
            }
            if round == 1 { shot("tv-40-search-timing", wait: 0) }
            for entry in readout.label.split(separator: ";") { print("mn-search-timing guess=\(guess ? "on" : "off") \(entry)") }
        }
        app.launchEnvironment["MN_E2E_NO_GUESS"] = nil
    }

    // ------------------------------------------------------------ best guess

    /// A described plot: the normal results first, then the AI's "Best
    /// Guess" row arrives on top (the focus is still on the keyboard), with
    /// the first guess's reason under it; down from the keyboard, the first
    /// guess has the focus. The server must have the AI's search on.
    func test7BestGuess() throws {
        enter()
        search("astronaut stranded on mars grows potatoes")
        let header = app.staticTexts["Best Guess"]
        XCTAssertTrue(header.waitForExistence(timeout: 90), "no Best Guess row")
        shot("tv-41-best-guess", wait: 2)
        let library = app.staticTexts["In Your Library"]
        if library.exists {
            XCTAssertLessThan(header.frame.minY, library.frame.minY, "the guess isn't on top")
        }
        XCTAssertTrue(app.staticTexts["best-guess-why"].exists, "no reason under the guess")
        // Down from the keyboard into the results: the first guess.
        for _ in 0..<4 where !focused(app).identifier.hasPrefix("poster-") {
            remote.press(.down)
            Thread.sleep(forTimeInterval: 1)
        }
        let poster = focused(app)
        XCTAssertTrue(poster.identifier.hasPrefix("poster-"), "no poster has the focus")
        if library.exists {
            XCTAssertLessThan(poster.frame.minY, library.frame.minY, "the focus isn't in the Best Guess row")
        }
        shot("tv-42-best-guess-focused", wait: 2)
    }

    // ------------------------------------------------------------ steps

    /// A fresh launch, signed in already: "Who's watching?" and the
    /// grown-up's PIN.
    private func enter() {
        app.launch()
        let grownUp = app.buttons["profile-Grown-up"]
        if grownUp.waitForExistence(timeout: 30) {
            choose(app, grownUp)
            if app.buttons["pin-1"].waitForExistence(timeout: 10) {
                for d in ["1", "2", "3", "4"] { choose(app, app.buttons["pin-\(d)"]) }
            }
        }
        XCTAssertTrue(app.tabBars.firstMatch.waitForExistence(timeout: 30), "Home didn't open")
        Thread.sleep(forTimeInterval: 2)
    }

    /// Down the page's rows from where the focus is, along each row to its
    /// end, until a See all has the focus; OK opens it. Rows are lazy (a
    /// See all exists only once its row has scrolled near it), so the
    /// remote walks to it as a person would. False when no row has one.
    private func seeAll() -> Bool {
        for _ in 0..<10 {
            var last = ""
            for _ in 0..<30 {
                let now = focused(app)
                let id = now.exists ? now.identifier : ""
                if id.hasPrefix("see-all-") {
                    remote.press(.select)
                    return true
                }
                // The same card still focused: the row's end, no See all on it.
                let here = id + "|" + (now.exists ? now.label : "")
                if here == last { break }
                last = here
                remote.press(.right)
                Thread.sleep(forTimeInterval: 0.4)
            }
            remote.press(.down)
            Thread.sleep(forTimeInterval: 1)
        }
        return false
    }

    /// The tab bar's tab named `name`: Menu brings the focus up to the
    /// tab bar from any page, then left or right to it.
    private func tab(_ name: String) {
        let button = app.tabBars.buttons[name]
        // Menu on a page goes back a page, then up to the tab bar; once the
        // bar has the focus another Menu would leave the app, so it stops.
        for _ in 0..<5 {
            if app.tabBars.buttons.matching(NSPredicate(format: "hasFocus == true")).count > 0 { break }
            remote.press(.menu)
            Thread.sleep(forTimeInterval: 0.8)
        }
        focus(app, button)
        Thread.sleep(forTimeInterval: 1.5)
    }

    /// Search's keyboard with `words` typed.
    private func search(_ words: String) {
        tab("Search")
        // Down from the tab bar into the search keyboard.
        remote.press(.down)
        Thread.sleep(forTimeInterval: 1)
        let field = app.searchFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 10), "no search field")
        // Clear what an earlier search left (backspaces), then type.
        if let old = field.value as? String, !old.isEmpty, old != field.placeholderValue {
            field.typeText(String(repeating: "\u{8}", count: old.count))
        }
        field.typeText(words)
        Thread.sleep(forTimeInterval: 3)
    }

    /// The first poster in the results named `title`, opened.
    private func openFirst(_ title: String) {
        let poster = app.buttons.matching(NSPredicate(format: "label == %@ AND identifier BEGINSWITH 'poster-'", title)).firstMatch
        XCTAssertTrue(poster.waitForExistence(timeout: 30), "\(title) isn't in the results")
        choose(app, poster)
    }

    /// One of the player's own menus in the transport bar (Subtitles,
    /// Speed...), opened as a person does: OK shows the bar (and pauses),
    /// up goes from the scrubber to the bar's buttons above it (down would
    /// open the info panel), right along them
    /// to the one named, OK opens it. The bar's buttons are a collection
    /// whose focus the accessibility tree doesn't always report, so the
    /// presses are the fixed ones, checked where it does.
    private func openMenu(_ name: String) {
        let button = control(name)
        // With the bar hidden, OK shows it (and pauses); its buttons are
        // above the scrubber.
        if !(button.exists && button.isHittable) {
            remote.press(.select)
            Thread.sleep(forTimeInterval: 1.5)
        }
        XCTAssertTrue(button.waitForExistence(timeout: 5), "no \(name) menu in the transport bar")
        focus(app, button, presses: 8)
        dump("tv-dbg-menu-\(name)")
        remote.press(.select)
        Thread.sleep(forTimeInterval: 1.5)
    }

    /// An item of an open menu of the player, counted from the bottom:
    /// the menu's items keep their focus out of the accessibility tree, so
    /// the remote goes down past the last item (the focus stops there) and
    /// up `fromBottom` items, then OK. The menus' orders are fixed
    /// (SystemPlayer.menus), so the count is too.
    private func chooseInMenu(fromBottom: Int) {
        for _ in 0..<10 {
            remote.press(.down)
            Thread.sleep(forTimeInterval: 0.25)
        }
        for _ in 0..<fromBottom {
            remote.press(.up)
            Thread.sleep(forTimeInterval: 0.3)
        }
        remote.press(.select)
        Thread.sleep(forTimeInterval: 1.5)
    }

    /// Play/Pause when the position stands still (a menu opened with OK paused it).
    /// tvOS's full-screen keyboard is up (its Next or Done button shows).
    private func keyboardUp() -> Bool { keyboardButton().waitForExistence(timeout: 3) }

    private func keyboardButton() -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label IN[c] {'next', 'done', 'Next', 'Done'}")).firstMatch
    }

    /// The full-screen keyboard's Next or Done, chosen with the remote.
    private func keyboardDone() {
        let button = keyboardButton()
        XCTAssertTrue(button.waitForExistence(timeout: 10), "no Next or Done on the keyboard")
        choose(app, button)
        Thread.sleep(forTimeInterval: 1.5)
    }

    private func keepPlaying(_ exact: XCUIElement) {
        let a = seconds(exact)
        Thread.sleep(forTimeInterval: 1.5)
        if abs(seconds(exact) - a) < 0.5 { remote.press(.playPause) }
    }

    /// A control of the system player by its name: its menus and buttons
    /// are cells or other elements in the accessibility tree (a transport
    /// bar's items are a collection), the app's own are buttons; never the
    /// words of a label.
    private func control(_ name: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label == %@ AND elementType != %d",
                                                             name, XCUIElement.ElementType.staticText.rawValue)).firstMatch
    }

    /// The app's accessibility tree as text, kept with the screenshots (to
    /// see what the system player shows where a screenshot can't name it).
    private func dump(_ name: String) {
        let a = XCTAttachment(string: app.debugDescription)
        a.name = name
        a.lifetime = .keepAlways
        add(a)
    }

    /// "0.6" (the test build's readout) as the menu writes it: "+0.6 s".
    private func menuWords(_ readout: String) -> String {
        let v = Double(readout) ?? 0
        return v > 0.0001 ? String(format: "+%.1f s", v) : v < -0.0001 ? String(format: "\u{2212}%.1f s", -v) : "0.0 s"
    }

    /// The test build's exact position, in seconds.
    private func seconds(_ exact: XCUIElement) -> Double { Double(exact.label) ?? 0 }

    /// Leaves a resume point `secondsBeforeEnd` before an episode's end, as
    /// a player paused there would: a watch is started for it and reported
    /// paused at that second.
    private func setResume(_ show: Int, season: Int, episode: Int, secondsBeforeEnd: Double) throws {
        // As the grown-up, whose profile the TV plays as: a resume point
        // is each profile's own. The test's token is the account's own
        // device, so it switches as a phone of the household would.
        let profiles = try walk.call("GET", "/api/v1/profiles")["items"] as? [[String: Any]] ?? []
        if let grown = profiles.first(where: { $0["name"] as? String == "Grown-up" })?["id"] as? Int {
            try walk.call("POST", "/api/v1/profiles/\(grown)/select", ["pin": "1234"])
        }
        let caps: [String: Any] = ["direct_containers": ["mp4"], "direct_video": ["h264"], "direct_audio": ["aac"],
                                   "hls_video": ["h264"], "hls_audio": ["aac"], "audio_channels": 2]
        let w = try walk.call("POST", "/api/v1/title/tv/\(show)/watch", ["caps": caps, "season": season, "episode": episode])
        guard let ticket = w["ticket"] as? String, let duration = w["duration_s"] as? Double, duration > secondsBeforeEnd else {
            XCTFail("no watch ticket for the episode"); return
        }
        // Paused, not stopped: a stop this near the end records the episode
        // as watched (the server's end rule, 90 %) and drops the resume
        // point. Short of the last 5 %, where a title page's Resume ends.
        let at = min(duration - secondsBeforeEnd, duration * 0.94)
        for event in ["start", "pause"] {
            try walk.call("POST", "/api/v1/watch/report", ["ticket": ticket, "event": event, "position_s": event == "start" ? 0 : at,
                                                          "duration_s": duration, "paused": event == "pause", "transcoded": w["mode"] as? String == "hls"])
        }
    }
}
