import XCTest
@testable import MovieNightKit
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif

/// The models read the server's answers as it sends them (snake_case, with
/// fields left out or null), and the client speaks to it as it expects.
final class ModelsTests: XCTestCase {
    func testCardWithMissingAndNullFields() throws {
        let c = try API.decoder.decode(Card.self, from: Data(#"{"key":"movie:1","media_type":"movie","tmdb_id":1,"title":"A","genres":null,"in_library":true}"#.utf8))
        XCTAssertTrue(c.inLibrary)
        XCTAssertFalse(c.watchlist)
        XCTAssertEqual(c.watched, 0)
        XCTAssertNil(c.genres)
        XCTAssertEqual(c.media, .movie)
    }

    func testARequestsDetailsAndAKidsEpisodes() throws {
        let c = try API.decoder.decode(Card.self, from: Data(#"{"key":"tv:5","media_type":"tv","tmdb_id":5,"title":"S","request":"pending","request_status":"requested","request_seasons":null,"request_episodes":[{"season":1,"episode":3}],"requested_by":"kim"}"#.utf8))
        XCTAssertEqual(c.requestSeasons, [])
        XCTAssertEqual(c.requestEpisodes, [EpisodeMark(season: 1, episode: 3)])
        XCTAssertEqual(c.requestedBy, "kim")
        XCTAssertEqual(c.requestStatus, "requested")
        let a = try API.decoder.decode(Approval.self, from: Data(#"{"id":7,"profile_id":3,"profile_name":"Kid","seasons":[2],"episodes":[{"season":1,"episode":4}],"created_at":"2026-11-29T10:00:00Z"}"#.utf8))
        XCTAssertEqual(Words.askedFor(seasons: a.seasons, episodes: a.episodes), "Season 2 · S1 E4")
        // An older server sends no episodes at all.
        let old = try API.decoder.decode(Approval.self, from: Data(#"{"id":8,"profile_name":"Kid","seasons":[],"created_at":"x"}"#.utf8))
        XCTAssertTrue(old.episodes.isEmpty)
    }

    func testRowsOfBothStylesAndAnUnknownRow() throws {
        let json = """
        {"rows":[
          {"id":"upnext","title":"Up next","style":"landscape","items":[{"title":"E","media_type":"tv","tmdb_id":5,"season":1,"episode":2,"progress":40}]},
          {"id":"trending","title":"Trending","style":"poster","more":{"key":"trending","title":"Trending"},"items":[{"key":"movie:2","media_type":"movie","tmdb_id":2,"title":"B"}]},
          {"broken":true}
        ],"note":null}
        """
        let out = try API.decoder.decode(RowsOut.self, from: Data(json.utf8))
        XCTAssertEqual(out.rows.count, 2)
        if case let .wide(id, _, _, items) = out.rows[0] { XCTAssertEqual(id, "upnext"); XCTAssertEqual(items.first?.progress, 40) } else { XCTFail() }
        if case let .posters(_, _, _, _, more, items) = out.rows[1] { XCTAssertEqual(more?.key, "trending"); XCTAssertEqual(items.count, 1) } else { XCTFail() }
    }

    func testWatchOutAndRequestBodies() throws {
        let w = try API.decoder.decode(WatchOut.self, from: Data(#"{"ticket":"t","mode":"hls","url":"/api/v1/stream/t/index.m3u8","title":"A","source":"library","subtitles":[{"index":3,"label":"English","codec":"subrip","default":true,"url":"/s/3.vtt"}],"duration_s":100.5}"#.utf8))
        XCTAssertTrue(w.isLibraryHLS)
        XCTAssertEqual(w.subtitles.first?.isDefault, true)
        XCTAssertEqual(w.durationS, 100.5, accuracy: 0.001)
        let caps = WatchCaps(directContainers: ["mp4"], directVideo: ["h264"], directAudio: ["aac"], hlsVideo: ["h264"], hlsAudio: ["aac"], audioChannels: 6)
        let body = try JSONSerialization.jsonObject(with: API.encoder.encode(WatchIn(caps: caps, season: 1, episode: 2, burnSubtitle: 4))) as? [String: Any]
        XCTAssertEqual(body?["burn_subtitle"] as? Int, 4)
        XCTAssertEqual((body?["caps"] as? [String: Any])?["direct_containers"] as? [String], ["mp4"])
    }

    func testNormalizeAndImages() {
        XCTAssertEqual(API.normalize(" movienight.example.com/ "), "https://movienight.example.com")
        XCTAssertEqual(API.normalize("http://10.0.0.2:8137"), "http://10.0.0.2:8137")
        let api = API(server: "https://m.example", token: "mn_app_x", transport: Stub())
        XCTAssertEqual(api.image("/a.jpg", size: "w185")?.absoluteString, "https://m.example/img/w185/a.jpg")
        XCTAssertEqual(api.absolute("/api/v1/x")?.absoluteString, "https://m.example/api/v1/x")
        XCTAssertNil(api.image(nil))
    }

    func testCallsCarryTheTokenAndA401SignsOut() async throws {
        let stub = Stub()
        let api = API(server: "https://m.example", token: "mn_app_x", transport: stub)
        let signedOut = expectation(description: "signed out")
        api.onSignedOut = { reason in
            XCTAssertEqual(reason, "This device's sign-in ran out")
            signedOut.fulfill()
        }
        stub.next = (401, #"{"detail":"This device's sign-in ran out"}"#)
        do {
            let _: Blank = try await api.get("/api/v1/me")
            XCTFail("expected a refusal")
        } catch let e as APIError {
            XCTAssertEqual(e.status, 401)
        }
        await fulfillment(of: [signedOut], timeout: 1)
        let sent = try XCTUnwrap(stub.last)
        XCTAssertEqual(sent.value(forHTTPHeaderField: "Authorization"), "Bearer mn_app_x")
        XCTAssertEqual(sent.value(forHTTPHeaderField: "X-Requested-With"), "movienight")

        stub.next = (422, #"{"detail":"Wrong PIN"}"#)
        do {
            let _: Blank = try await api.post("/api/v1/profiles/2/select")
        } catch let e as APIError {
            XCTAssertEqual(e.message, "Wrong PIN")
            XCTAssertEqual(stub.last?.httpMethod, "POST")
        }
    }

    func testOutboxKeepsChangesOfflineAndDropsRefusals() async throws {
        let stub = Stub()
        let api = API(server: "https://m.example", token: "mn_app_x", transport: stub)
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("outbox-\(UUID().uuidString).json")
        let online = Flag()
        online.value = false
        let box = Outbox(api: api, file: file, isOnline: { online.value })
        await box.send("POST", "/api/v1/title/movie/1/watchlist")
        let waitingOffline = await box.waiting
        XCTAssertEqual(waitingOffline, 1, "offline: kept")
        XCTAssertNil(stub.last)

        // A new Outbox on the same file (the app restarted) still has it.
        let again = Outbox(api: api, file: file, isOnline: { online.value })
        let waitingAfterRestart = await again.waiting
        XCTAssertEqual(waitingAfterRestart, 1)

        online.value = true
        stub.next = (404, #"{"detail":"No such list"}"#)
        let refused = Flag()
        await again.setHandlers(refused: { _ in refused.value = true }, synced: nil, count: nil)
        await again.flush()
        let waitingAfter = await again.waiting
        XCTAssertEqual(waitingAfter, 0, "a refusal for good is dropped")
        XCTAssertTrue(refused.value, "and the person is told")
        let lost = await again.clear()
        XCTAssertEqual(lost, 0)
    }
}

final class Flag: @unchecked Sendable {
    private let lock = NSLock()
    private var _v = false
    var value: Bool {
        get { lock.lock(); defer { lock.unlock() }; return _v }
        set { lock.lock(); _v = newValue; lock.unlock() }
    }
}

/// A stand-in for the network: answers with `next`, keeps the last request.
final class Stub: Transport, @unchecked Sendable {
    var next: (Int, String) = (200, "{}")
    var last: URLRequest?

    func send(_ request: URLRequest) async throws -> (Data, HTTPURLResponse) {
        last = request
        let r = HTTPURLResponse(url: request.url!, statusCode: next.0, httpVersion: nil, headerFields: nil)!
        return (Data(next.1.utf8), r)
    }
}
