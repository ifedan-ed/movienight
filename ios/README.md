# Movie Night for iPhone and Apple TV (native)

The iPhone and iPad app for Movie Night, written in Swift and SwiftUI, and
beside it the Apple TV app ([Apple TV](#apple-tv) below). It
replaces the Expo app on iOS under the same bundle id
(`com.example.movienight`, App Store Connect app 0000000000, team
YOURTEAMID), as version 1.1.0 (1.1.1 since the Reelwise names on every
screen; both apps share the version in `project.yml`), so it ships as an
update of the store app.
On the App Store it is called Reelwise (since 2026-12-02), and every screen,
message and device name in the iPhone and Apple TV apps says Reelwise (the
server is Reelwise too; folders, targets and bundle ids keep the old name).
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
Shared/                     code the iPhone and Apple TV apps both compile: Keychain,
                            sign-in calls, error reports, picture store, avatars
MovieNightTV*/              the Apple TV app, its tests and walkthrough (Apple TV, below)
Packages/MovieNightKit/     the shared Swift package:
  Sources/MovieNightKit       models, API client, outbox, cache, subtitle parsers,
                              fMP4 times, words: Foundation only, tested on Linux too
  Sources/MovieNightPlayback  the player's engine (PlayerModel, codec caps, lock-screen
                              controls): AVFoundation and UIKit, no SwiftUI
scripts/                    XcodeGen (pinned), the test simulators, the clock test stream,
                            the TV's icons, the walkthrough's screenshot names
```

## Apple TV

`MovieNightTV/` is the Apple TV app: its own SwiftUI screens for the Siri
Remote and the TV's focus, on the same package (`MovieNightKit`, and
`MovieNightPlayback`'s `PlayerModel` for playback) and the same shared code
(`Shared/`: the Keychain, the sign-in calls, error reports, the picture
store, the profile pictures). It has the same bundle id as the iPhone app,
so it is the tvOS platform of the same App Store app: one purchase covers
both, and on the store it is Reelwise as well.

What it does, with the Android TV app as the feature reference
(docs/tv-design.md) and tvOS's own look and focus:

- Sign-in: the server's address once (https only), then a code and its QR
  code (the website's `/link`, or a phone's Profile → Sign in a TV); the TV
  is in by itself a few seconds after the code is entered. A username and
  password where the server allows them. The account it was on before is
  named when it asks for a code, so its grown-ups' phones are told the TV
  wants in. Sign Out signs the token out on the server too.
- "Who's watching?" with the PIN pad, once per start and from Profile.
- Tabs along the top: Home, Movies, Shows, Search, My Lists and the
  profile. Home, Movies and Shows are the website's three Home tabs (For
  You, Movies, Shows), each built the same way from the person's own Home
  rows for it (`/api/v1/home?tab=`, then `/api/v1/rows/{key}`): the
  focused title's backdrop, name and plot above the rows (the tab's
  Featured titles, Continue watching and Up next as wide cards that play
  at once, then the rows chosen, ordered and hidden on the website's Home
  rows screen, the lists and AI rows among them), See all on each row the
  server has more of. Movies and Shows also start with a Browse row
  (Browse Movies or Browse Shows, then each genre), the website's
  Discover: the sort and genre above a grid that loads as the focus nears
  its end, the genre chosen already. Search is tvOS's own search
  keyboard with the results below it as you type (in the library, not in
  it, people). A described plot, best
  said with the Siri Remote's dictation, also gets the AI's best guess as
  on the iPhone: asked only once the normal results are on screen (at
  once for dictated words, after 1.2 s without a change for typed ones),
  its "Best Guess" row appears when it arrives, on top while the focus is
  on the keyboard, after the title rows once it is in the results, with
  the focused guess's reason under it. A kid's profile gets only guesses
  within its age limit, as on the iPhone. My Lists has the
  Watchlist, Favorites, Your Ratings, the requests and the person's lists,
  each with See all. The profile's page has Recently Watched (See all:
  everything watched; an episode opens its season) and Your Requests.
- A title's page: Resume (with what is left) or Play, Start Over,
  Watchlist, Favorite, Add to List, or Request and how far it is; a show's
  seasons, the cast, More Like This. A season's page: each episode with its
  still and plot, OK plays it or asks for it, and Request Season. A
  person's page with what they are known for.
- The player is tvOS's own (AVPlayerViewController) on `PlayerModel`: the
  remote does what it does in every film app (scrub with clicks or swipes,
  left and right for 10 seconds, swipe down for the info panel, Menu to
  hide the controls and leave), and the TV matches the film's frame rate
  and dynamic range. Movie Night's parts are added through its extension
  points: the transport bar's Subtitles menu (the file's tracks, those
  found online, the delay in steps of a tenth, a half and a whole second,
  Download Subtitles), Audio for a converted
  stream, Speed and Next Episode; Skip Intro; the title, plot, chapters and
  a Details tab (cast, the stream) in the info panel; and the subtitle
  lines, drawn by the app from the player's clock under the controls.
  At an episode's credits an Up next card counts down and the next episode
  starts in the same player (Play Next Episode, Cancel).
- Error reports as the iPhone app's, without MetricKit (tvOS has none):
  Objective-C exceptions and the errors the app reports.

The rules the screens follow are plain functions in `MovieNightKit` and
tested on Linux with the rest (`PlayerChoices`: what the player's menus
list and say; `ServerAddress`, `PinPad`, `ResumeRule`,
`Words.requestStatus`, `BestGuess`: when Search asks for the guess and
where its row goes).

Not in the TV app (on the phone and the website): ratings, settings,
emails, devices, a kid's request approvals.
No top shelf extension yet (the home screen shows the app's own picture).

## Layout of the TV app

```
MovieNightTV/App/      the app, its model (TVModel), the loaders
MovieNightTV/UI/       sign-in, Who's watching, the tabs and pages, cards and rows
MovieNightTV/Player/   the system player and what the app adds to it
MovieNightTVTests/     the TV app's own tests (and HLSClockTests from MovieNightTests)
MovieNightTVWalk/      the walkthrough: the remote's presses and screenshots
Shared/                the code both apps compile
scripts/tv-icons.py    draws the layered icon and the top shelf images
```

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
scripts/release-apps.sh --apps tvos --tvos-type appstore --tvos-build-number 1 # the Apple TV app, TestFlight
```

The Apple TV app is the lane `ios tv` (job `tvos` of the release
workflow): the same steps with a tvOS profile, `generic/platform=tvOS` and
an upload as an Apple TV build. Its build numbers are a count of their own
(tvOS has its own builds in App Store Connect). Ad hoc needs an Apple TV
registered with the team; TestFlight doesn't. The lane is built and
checked to the point of signing on each test run only as an unsigned
build: the first signed release is its first full run.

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

Every push that changes `ios/` runs both apps' XCTest suites on GitHub's
macOS runners (the public copy's `.github/workflows/apple.yml`: an iPhone
simulator and an Apple TV simulator, unsigned).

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
- Two other runs of the same script, with no household:
  `TV_WALK_STORE=1 scripts/tv-walk.sh OUT_DIR` takes the App Store's Apple
  TV screenshots (`test0StoreShots`: Home, Movies, Search, a film, a
  person, a show and its season, My Lists, the profile) against the
  made-up catalogue (`mobile/store-demo`), signed in by the test-only
  `MN_E2E_TOKEN`; `TV_WALK_REVIEW=1 scripts/tv-walk.sh OUT_DIR` does what
  App Review does (`test8ReviewerPlay`: the review account's password
  sign-in on the App Review demo, movienight.example.com, a film opened
  from Search, Play, the position moving, the right arrow jumping ahead),
  with the password from
  `/path/to/secrets/movienight-appreview-password` and the sign-in's device
  token deleted afterwards.
- The Apple TV walkthrough (`MovieNightTVWalk`, XCUITest pressing the
  Siri Remote's buttons) runs in the same workflow against the live
  server, started from a feature branch's checkout here by
  `scripts/tv-walk.sh OUT_DIR`: a temporary household
  (`mobile/scripts/ios-family.sh` as `tv-walk-family`), the run's secrets
  set and removed again, the results sealed with age and opened into
  `OUT_DIR/shots`. It signs in by code (the test enters the code as a
  phone would), tries a wrong PIN and the right one, walks every tab
  (on Movies and Shows: their Home rows, a row's See all and Browse), a
  title, a person and a season, plays The Martian (the position moves, the
  right arrow jumps 10 s, a subtitle found online shows, the delay moves
  +0.6 s, the subtitle is removed again, Menu returns to the title), and
  plays The Sketch Show's last episode of season 1 from near its end into
  Up next and season 2's first episode; then Profile's Recently Watched
  and the Watched page with what it played. Search is timed with the best
  guess and without it in turns (`test6SearchTiming`: a test build started
  with `MN_E2E_NO_GUESS=1` never asks for it; the times go to the log as
  `mn-search-timing` lines), and a described plot's Best Guess row is
  checked (`test7BestGuess`). `TV_WALK_ONLY="test1SignInWithACode
  test6SearchTiming"` runs only the tests named (the first signs the TV
  in, so the others need it).
