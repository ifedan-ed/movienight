# Movie Night for iPhone (native)

The iPhone and iPad app for Movie Night, written in Swift and SwiftUI. It
replaces the Expo app on iOS under the same bundle id
(`com.example.movienight`, App Store Connect app 0000000000, team
YOURTEAMID), as version 1.1.0, so it ships as an update of the store app.
On the App Store it is called Reelwise (since 2026-12-02), the name under
its icon and on Home and the sign-in screen; the server is still Movie Night.
It talks only to the Movie Night API (`/api/v1`), the same one the website,
the Android phone app and the Android TV app use.

## What it does

- Sign-in: the server's address, then whatever that server offers
  (`GET /api/v1/auth/methods`): username and password, the browser sign-in
  (OIDC, in a private sheet with PKCE, `/app/connect`), and a code with its
  QR code to approve on another device (`/link`), as a TV signs in. The
  device token is kept in the Keychain under the same names the Expo app
  used, so people updating from it stay signed in.
- "Who's watching?" with the PIN pad, once per start and after each sign-in
  on an account with more than one profile.
- Home (For You, Movies, Shows; the hero; the rows chosen on the website),
  Search (titles, people, a described plot with the AI's best guess),
  Discover, title pages (scores, Play/Resume/Start over or the request's
  state, Up next, Watchlist, Watched, Rate, Favorite, Add to list, ratings,
  details, seasons, cast, More like this), season pages (ticks, an episode's
  own heart and stars, Request for one episode, Request season, and each
  episode's request in its row), people, Lists and list pages, Watchlist, Favorites,
  Ratings, Requests (what of a show was asked for, by whom, and how far
  it is; an episode request opens its season), and Asked by a kid, where a
  grown-up answers a kid's request with Request it or Say no. A kid's
  request whose profile waits for a grown-up shows "Asked a grown-up".
- Profile: numbers, recently watched, Switch profile, subtitles, emails,
  time zone, Jellyfin, signed-in devices, Sign in a TV (type the code or scan
  the TV's QR code), Notifications, and Sign out (`POST /api/v1/app/sign-out`
  signs this phone's own token out on the server, on any profile).
- Offline: every answer is kept for a week and shown at once; changes
  (watchlist, ratings, ticks, lists, watched) wait in an outbox until the
  server has them, in order.
- Light and dark appearance, following the phone.
- Notifications, sent by the server straight to Apple (APNs): a request
  ready to watch, a new episode of a show being watched, a kid asking for a
  title (Request it and Say no on the notification), and a TV asking to
  sign in to the account (Sign it in on the notification). Each kind can be
  switched off in Profile → Notifications, per profile. The server side is
  `server/internal/push` (settings `APNS_KEY_BASE64`, `APNS_KEY_ID`,
  `APNS_TEAM_ID`, `APNS_TOPIC`; docs/configuration.md).
- Crash and error reports through the Movie Night server
  (`/api/v1/errors/app`, forwarded to GlitchTip), with no person, token or
  query in them: crashes come from MetricKit at the next launch.

### The player

AVPlayer, with the controls drawn by the app in the Android TV app's look,
adapted to touch: the title and episode, badges (4K, HDR10, Dolby Vision,
the sound, the subtitle), the clock and "Ends at", the seek bar with
chapter marks and a preview bubble while dragging, back and forward
10 seconds, Subtitles, Audio, Chapters, Speed, Info and the next episode.
A double tap on the left or right third jumps 10 seconds (taps add up).
Skip intro and credits, picture in picture, AirPlay, and the lock screen's
controls (play, pause, ±10 s, the position). At the credits of an episode
(the server's mark, or its last 30 seconds) an Up next card counts down
10 seconds, while the film plays, to the next episode, the next season's
first included; Play now starts it at once, Cancel lets the episode end and
stop there. Resume on a title page starts at the second it shows.

- `POST /api/v1/title/{media}/{id}/watch` with what this phone decodes
  (`Player/Caps.swift`): MP4 plays as the file; MKV comes as HLS with the
  streams copied; DTS and TrueHD, which no iPhone decodes, are converted.
  The stream addresses carry their own ticket, so an AirPlay receiver can
  play them too.
- Resume, and reports every 10 seconds (`/watch/report`), as the TV.
- Seeks are exact: zero tolerance, and while one runs the bar shows its
  target, so taps of +10 s add up.
- Subtitles are drawn by the app from the player's time: WebVTT, SubRip and
  ASS (`MovieNightKit/Subtitles.swift`), with the delay by tenths of a
  second, Download subtitles, and removing one found online.

AVPlayer places each HLS segment of the media service by its own timestamps
(`tfdt`), so its time is the file's own time and the subtitles need no
correction. `MovieNightTests/HLSClockTests` proves it on a clip whose frames
carry their own number (`scripts/clock-test-stream.sh` makes the stream,
cut as the media service cut remuxes before December 2026). The media
service now lists each segment's true length and makes the same segment
whichever ffmpeg run makes it, so the playlist's times and the segments'
agree as well.

## Layout

```
project.yml                 the Xcode project, made by XcodeGen
MovieNight/App/             the app, its model, sign-in, Keychain, links, error reports
MovieNight/UI/              the screens and shared views
MovieNight/Player/          the player
MovieNightTests/            tests that need iOS (AVPlayer's clock and seeks)
Packages/MovieNightKit/     the shared Swift package:
  Sources/MovieNightKit       models, API client, outbox, cache, subtitle parsers,
                              fMP4 times, words: Foundation only, tested on Linux too
  Sources/MovieNightPlayback  the player's engine (PlayerModel, codec caps, lock-screen
                              controls): AVFoundation and UIKit, no SwiftUI
scripts/                    XcodeGen (pinned), the test simulator, the clock test stream
```

## An Apple TV app later

The package is laid out for a tvOS target built from the same code: it
declares iOS and tvOS, `MovieNightKit` is Foundation only, and
`MovieNightPlayback` (the watch API, AVPlayer, exact seeks, the app's own
subtitle lines, reports, Now Playing) uses nothing a TV lacks. A tvOS app
would be a second target in `project.yml` depending on both products, with
its own SwiftUI screens and a remote's controls drawn over the same
`PlayerModel`. Not built yet.

## Building

There is no Mac on the server: release builds run on GitHub's macOS
runners with fastlane (`fastlane/Fastfile`, lane `ios release`), started
from the server by `scripts/release-apps.sh`
([mobile/RELEASING.md](../mobile/RELEASING.md), section 2). The job runs
the unit tests on a simulator, makes the Xcode project with a pinned
XcodeGen (`scripts/xcodegen.sh`), gets or makes the provisioning profile
through the App Store Connect API key, archives, exports and checks the
signature:

```bash
scripts/release-apps.sh --apps ios --ios-type appstore --ios-build-number 22   # TestFlight
scripts/release-apps.sh --apps ios --ios-type adhoc --ios-build-number 23      # the registered devices
```

The build number is the script's input, above every build in App Store
Connect (the Expo builds' included); the version is `MARKETING_VERSION` in
`project.yml`. On a Mac: `ios/scripts/xcodegen.sh`, then open
`ios/MovieNight.xcodeproj`.

The walkthrough's simulator build is still an EAS custom build, unsigned
(`.eas/build/ios-native.yml`): `npx eas-cli@latest build -p ios --profile ios-native-sim`
in `mobile/`.

### Notifications on a device

The signed builds carry the notifications entitlement (`aps-environment`,
in `MovieNight/MovieNight.entitlements`). Push Notifications is on for the
App ID `com.example.movienight` (no certificate is needed: the server signs
with the team's APNs key). If the capability is ever switched off and on
again:

1. make the provisioning profiles again so they include the capability:
   run the release once with `--ios-renew`, which has fastlane make new
   ones through the API key;
2. deploy the server with migration 0035 and the four `APNS_*` settings
   (docs/configuration.md).

Without it the app is the same, with no notifications (registering fails
quietly; Profile → Notifications still keeps the per-profile choices).

## Testing

- MovieNightKit on Linux, in the official Swift image:
  `docker run --rm -v $PWD/ios/Packages/MovieNightKit:/src -w /src swift:6.2-noble swift test`.
- Every release build (GitHub's macOS runner) and the `ios-native-sim`
  test build (EAS) run the app's and the package's XCTest suites on a
  simulator first.
- The walkthrough (`mobile/.maestro/ios/walk.yaml`) on an `ios-native-sim`
  build, as a temporary user of your own (`TEST_USER`; `--end` deletes it
  and everything of its), in light and in dark. From a worktree,
  `COMPOSE_DIR` points at the live checkout:

  ```bash
  export TEST_USER=ios-walk-$USER COMPOSE_DIR=/path/to/live/checkout
  T=$(mktemp); mobile/scripts/test-session.sh > "$T"
  cd mobile && scripts/e2e.sh "$T" .eas/workflows/ios-walk-rerun.yml -F build_id=<id> -F flow=walk -F appearance=dark
  scripts/test-session.sh --end; rm "$T"
  ```

  Every screen gets a screenshot (Favorites, Ratings and a list named
  "Walk picks" too, when the user has one); then a film plays and the flow
  checks the position moves, ±10 s lands 10 s away, a drag lands far along,
  a subtitle found online shows at once, its line holds through a 30-second
  pause, playing again carries on from the same second, the delay moves,
  the subtitle is removed again, and Resume starts where it stopped. Then
  Up next (`upnext.yaml`): the card at an episode's credits, Cancel, and
  the countdown running out into the next season's first episode.
- `flow=profiles` on the household of `mobile/scripts/ios-family.sh`:
  "Who's watching?", the PIN pad (a wrong PIN, then the right one), a kid's
  request that asks a grown-up, and the grown-up's Asked by a kid, answered with Say no.
- Notifications: the server's side is tested in Go (`internal/push`: each
  kind once, to the right phones, switched off per profile, episode
  requests only once their episodes are all here; `internal/server`: the
  routes). A simulator build is unsigned, so it gets no APNs token: the
  registration and a real notification are checked on a device, with the
  ad hoc build.
