# Movie Night for Android TV

A native Android TV app for Movie Night: Jetpack Compose for TV (androidx.tv
Material) for the screens and Media3 ExoPlayer for playback. It talks to the
same Movie Night API as the phone app. On the TV it is called Reelwise: the
launcher entry, the sign-in screen ("Reelwise address") and its messages
(package names stay as they were). Why it is its own app, and what it
leaves to the phone, is in [docs/tv-design.md](../docs/tv-design.md).

## What it does

- Sign in by code (enter it on a phone under Profile → Sign in a TV, or on
  the website's `/link` page, which the QR code opens), or with a username
  and password. The server address is typed once, and only an https://
  one is taken. Sign out of this TV signs the token out on the server too
  (`POST /api/v1/app/sign-out`), so it leaves the account's Signed-in
  devices. The sign-in is never in a backup or a transfer to a new device.
- "Who's watching?" with PINs.
- Home: a spotlight on the focused title over rows of posters, the same rows
  as the website's Home rows setting. Continue watching plays at once. A
  row the server says has more than it shows (`more`) ends with a See all
  card, as on the website and the Apple TV app: one of the person's lists
  opens that list, every other row (Because you watched, TMDB's rows, the
  library's, the watchlist) a grid of the row's key on that tab
  (`GET /api/v1/browse`), both loading 40 more as the focus nears the end.
  AI rows and Continue watching have none. Row names stay plain, so Up and
  Down go from row to row.
- Search the way TV apps do it: an on-screen keyboard on the left (a to z,
  0 to 9, space, delete, clear), the words above it and the results on the
  right ("In your library", "Not in your library"), updating as you type.
  The remote moves freely: Right (or Down at the bottom) from the keys goes
  into the results, Left at a row's first card or Up on the first row comes
  back to the key last used; there is no Search key to press. Back in the
  results goes to the keys, Back on the keys to the drawer. A mic key uses
  the TV's speech recognizer when it has one (hidden otherwise); a keyboard
  key opens the TV's own keyboard on the words (Back hides it, Right then
  reaches the results); a hardware keyboard types from anywhere on the page.
- A described plot gets the AI's best guess, as on the phone (the server
  says when the words look like a description: four or more words and no
  title matching them closely). The mic suits it best: the remote's
  microphone through Android's speech recognizer. The guess is asked only
  once the normal results are on screen (at once for spoken words, after
  1.2 s without a change for typed ones, so a description typed key by key
  isn't asked about at every letter), on an HTTP dispatcher of its own, so
  it never takes a place the next search or the posters need. Its "Best
  guess" row appears when it arrives: on top while the focus is at the
  keys, after the title rows when the focus is already in the results (so
  nothing moves under it), with the focused guess's reason under the
  posters. A kid's profile gets only guesses within its age limit, as on
  the phone (the server leaves the others out).
- Movies and Shows (sort and genre, a grid that loads as you go),
  My lists (Watchlist, Favorites, Your ratings and every list the person
  can see as rows, theirs first; a row's name or See all opens the whole
  collection as a grid; a row's first page is asked for as it comes into
  view, with the next two, and a list the server counts as empty is left
  out),
  Profile (switch profile, sign out, recently watched, your requests).
- A title page with Resume or Play focused, Start over, Watchlist,
  Favorite, Add to list (the person's own lists with a check on those that
  have it, and New list), Request for a title no library has, a show's
  seasons and episodes, More like this.
- Back to a page lands where you left it: Home, Search, Movies, Shows, My
  lists, Profile and the title page keep the row, the card or button with
  the focus and the scroll (and Search its words, its key or result and
  the key last used, Movies and Shows their sort and genre, a show its
  season).
- The player: Movie Night's own stream (`POST /api/v1/title/{media}/{id}/watch`),
  resuming where the last play stopped, with progress reports. Over the
  picture, a translucent panel at the bottom: the title (and the episode's
  number and name), its poster or still, badges for the picture (4K, 1080p,
  HDR10, Dolby Vision, HLG), the sound (Dolby Digital 5.1, DTS, AAC 2.0...),
  the subtitle's language and a changed speed, the clock and "Ends at", and
  the seek bar with chapter marks and a preview of where a seek lands (its
  time and chapter). Below it: back and forward 10 seconds, play/pause,
  Subtitles, Audio, Chapters, Speed, Info and the next episode. Paused, the
  picture dims under the panel, which adds the plot. Up (or the remote's
  Info key) opens the info screen: plot, cast, and the file as it plays.
  Everything fades in and out.
- The remote: with the panel hidden, left and right jump 10 seconds, up
  opens the info screen, OK or down bring the panel; on the seek bar, left
  and right move the preview (faster while held) and OK or a moment's pause
  seeks there. Back closes a menu or the info screen, hides the panel, then
  leaves. The TV's media session handles media keys and the Assistant.
- Subtitles: the file's tracks, subtitles found online, and Download
  subtitles, as on the website: the profile's language (or another), the
  results best first (Match, HI and MT marked), machine-translated ones only
  on request; a pick shows at once while the film plays on, and is kept for
  the household; a bin removes one. The delay moves the lines by a tenth of a
  second, saved on the server for a subtitle found online (every device gets
  it) and on the TV per title for the file's own. The title's next play
  starts with the last pick (`PUT .../subtitle-choice`).

- Up next: at an episode's credits (the server's credits mark), or 30 s
  before its end, a card with the next episode's still, name and SxxEyy
  counts down 10 s and plays it (across seasons too) in the same audio
  language; Play now and Cancel (or Back). Leaving at the credits records
  the episode as watched. Nothing at the end of a film or a show's last
  episode in the library.
- Coming back where it was left: the Home button pauses the film; back in
  the app, it is at the same second, paused, with the controls up. The
  screens open (Home, a title, the player), what had the focus on each
  (Home's row and card, a title's button, season or episode) and the
  player's second, audio, subtitle and speed are saved (`ui/Saved.kt`), so
  this also holds after Android has ended the app in the background. Saved
  screens older than 24 hours, from another sign-in or another profile
  start on Home instead; coming back into a title or the player skips
  "Who's watching?".

- Crash reports, as the phone app sends them: to the Movie Night server
  (`POST /api/v1/errors/app`), which forwards them to the collector with
  its own key, when the server says it takes them (`GET
  /api/v1/auth/methods`). A crash is written down as it happens and sent on
  the next start (`crash/`): the exception, its stack and the versions,
  never the person, a token or an address's query.

The device token goes only to the server's own API (`<server>/api/...`):
the player's stream, segments and subtitle files are fetched without it,
since their links carry a ticket of their own and may be on another host.

The app tells the server which codecs this TV decodes or passes through to a
receiver (`player/Caps.kt`), so the server sends the file as it is when the
TV can play it and converts only what it can't. MP4, WebM and MKV files are
played as they are (Media3 reads each itself), so most plays start at once
with nothing to convert. The server sends HLS instead when the file's
default sound is one the TV can't decode or pass through (DTS or TrueHD
without a receiver), or when a picture subtitle is burnt in. In a file
played as it is, picking another audio track switches it in the player, or
asks the server for HLS with that track when the TV can't play it. A file
without an index (a few MKVs) can't seek, so the player swaps it for HLS
from the same second. A file played as it is has an HTTP/1.1 connection of
its own: on the media host's shared HTTP/2 connection, the paused read of
the film held up the subtitle file behind it.

Two timing rules keep subtitles on the picture (`player/HlsTimeline.kt`,
`player/Subtitles.kt`):

- The media service's HLS is read on the file's own clock. Its playlist
  listed every segment as 6 seconds, but a remux cuts at the file's own
  keyframes, so a segment could begin seconds (minutes, late in a film
  with long gaps between keyframes) from where the playlist said. The
  media service now lists each remux segment's true length; the rule
  stays, for a media service from before that. Media3 would place the first segment it reads (at a start, a resume,
  or a seek outside what it holds, which includes every jump back) at the
  playlist's time and shift picture and sound by the difference while the
  subtitles kept the file's time. The segments carry the file's own
  timestamps, so the player keeps them.
- Text subtitles are drawn by the player itself: the file is fetched and
  parsed once (Media3's WebVTT, ASS and SubRip parsers), and the lines on
  screen are chosen from the player's position every 40 ms, with the delay.

## Layout

```
app/src/main/java/com/example/movienight/tv/
  MainActivity.kt, MovieNightApp.kt   the activity, links, image loading
  api/                                the API client, session, models
  player/                             PlaySession (watch API + Media3), the player screen, codec caps
  ui/                                 the screens, the drawer, cards, theme, icons, saved screens
                                      (Search.kt the search page, SearchKeys.kt its keyboard's keys and rules)
  crash/                              crash reports (written at the crash, sent on the next start)
```

## Building

The app has its own Gradle build (Gradle 8.14, Android Gradle Plugin 8.13,
Kotlin 2.2, JDK 17, compile and target SDK 36, minimum SDK 26). Release
builds run on GitHub's runners with fastlane (`fastlane/Fastfile`, lane
`android tv`: the unit tests, then a signed APK or bundle), started from
the server by `scripts/release-apps.sh`
([mobile/RELEASING.md](../mobile/RELEASING.md), section 2):

```bash
scripts/release-apps.sh --apps tv --tv-artifact apk --tv-version-code 1009                              # sideloading, /tv
scripts/release-apps.sh --apps tv --tv-artifact aab --tv-version-code 1010 --tv-play-track tv:internal --play-status draft  # Google Play, a draft
```

Every APK is first opened on an Android TV emulator there
(`mobile/.maestro/release/tv-smoke.yaml`). The lane signs with the
keystore of the Play listing `com.example.movienight`, the key the phone
app is signed with too (copied from EAS), so a release APK installs over an
earlier TV install of Movie Night and Play takes the bundle. Raise
`versionName` in `app/build.gradle.kts` for a new version; the version code
is the release script's input.

The walkthrough's test APK is built by the walkthrough itself on GitHub
(below), or here with Gradle:

```bash
./gradlew :app:assembleRelease -Pe2e=true    # test APK, debug key, with the test links
./gradlew :app:assembleRelease               # debug key, no test links
```

Without signing settings both sign with the debug key, which doesn't
install over a signed install: uninstall that first. A test build
(`-Pe2e=true`) also accepts `movienight://e2e-signin?token=&server=`, which
the walkthrough signs in with, and `movienight://e2e-crash`, a crash on
purpose for the crash report check; other builds ignore both links.

### Google Play

One listing, two apps: the Expo phone app on the phone tracks, this app on
the Android TV tracks (`tv:production`, `tv:beta`, `tv:internal`). Play
serves a TV-track bundle only to TVs because its manifest requires
`android.software.leanback` and doesn't need a touchscreen (and has the
TV banner and the leanback launcher entry). Version codes are one count for
the whole package across every track, so the TV app has its own range,
well above the phone's:

| | Version codes |
|---|---|
| Phone (Expo app) | 1, 2, 3, ... (8 on production; 7 was the Expo TV bundle; 9 is the first fastlane APK) |
| This app | 1001 and up (1007 on the TV track; 1008 is the first fastlane APK): `--tv-version-code` of the release script, above every TV build |

`--tv-play-track tv:internal` (or `tv:production`) puts the bundle on that
track; `--play-status draft` leaves it for Play Console, `completed`
releases it to everyone once Google has reviewed it.

Gradle properties:

| Property | Default | What it does |
|---|---|---|
| `tvApplicationId` | `com.example.movienight` | The package name |
| `tvVersionCode` | `1` | The version code |
| `e2e` | `false` | A test build (see above) |

A release build without signing settings is signed with the debug key.
The fastlane lane signs through the Android Gradle plugin's injected
signing properties instead (the keystore from the release environment's
secrets); `MN_TV_KEYSTORE`, `MN_TV_KEYSTORE_PASSWORD`, `MN_TV_KEY_ALIAS` and
`MN_TV_KEY_PASSWORD` still work for a signed build by hand.

## Testing

`mobile/.maestro/tv/native.yaml` walks every screen by remote on an Android
TV emulator (1920 x 1080) and plays a film: the position moves, OK pauses,
play/pause plays again, the info screen opens and closes, the subtitle menu
opens, Download subtitles finds subtitles and the best one shows at once,
the delay moves +0.3 s, the subtitle is removed again, Back returns to the
title. Then it presses Home mid-film, comes back (the same second, paused),
presses Home again, ends the app's process (`killApp`, as Android does)
and opens it, three times: the player is back at that second (within 2 s),
paused, its picture on screen, and Back goes to the title page; and a card
opened from Home has the focus again after Back (`native-return.yaml`).
In a test build the line on screen is also read through a 30-second
pause (it must stay the same), and the emulator's log (tag `mn-sync`) has
every line with the position it was drawn at and, for HLS, each new
reader's first frame time beside the playlist's.

A cold return opens the stream playing nearly silent and pauses on the
first frame Media3 draws (a seek after pausing would leave the picture
black until Play). That frame is decoded from the keyframe before the saved
second, so it can take a few seconds (about three on the emulator); the
screen says Loading until it is drawn, then Paused, and the walk waits for
Paused. The clock then shows the saved second; the picture is
that second's frame because the media service starts a resume's run where
it begins (`server/internal/media/engine`, `Segment`). Against a media
service from before that change the picture is the file's next keyframe
after the segment's playlist time (32.7 s for a return to 20.9 s in The
Martian): the emulator's log line `mn-sync ... reader from init.mp4: first
frame at` shows which, and must not be past the saved second.
`native-cold-return.yaml` (flow native-cold-return) is that return alone: signed in, The Martian played from its start for
about fifteen seconds, then `native-return.yaml`.

The unit tests (`app/src/test`, run by every release and test build before it packs:
`:app:testReleaseUnitTest`) cover the player's words and numbers, which
subtitle lines show at a moment, the timestamp rule above, the codec caps
and which audio tracks play in the player (`CapsTest`), and which saved
screens come back (`SavedNavTest`), Search's keyboard: its layout, what
each key types and where the D-pad goes from each key (`SearchKeysTest`),
and the best guess's rules: when it is asked, where its row goes, its
dispatcher, the server's answers (`BestGuessTest`), Home rows' See all:
the server's `more` and `list_id` read, where each row's See all goes and
each grid's pages (`SeeAllTest`), and My lists: every list, in order, the
empty ones left out, which rows are asked for (`ListsTest`).

`mobile/.maestro/tv/native-see-all.yaml` (flow native-see-all; the test
user gets one of the install's shared lists pinned on Home first) goes Right along Home's
first row to See all, opens the grid and goes Down until posters of the
second page are on screen, Back to See all, the pinned list's See all,
then My lists past its 20th row and a late list's grid.

`mobile/.maestro/tv/native-search.yaml` walks Search by remote (part of the
native walk, or on its own as flow search): "martian" typed with the D-pad
(`search-martian.yaml`), into the results and back to the key without a
Search key, a result opened and Back to it, Back to the keys, a hardware
keyboard's letter and delete, the TV's own keyboard opened and put away,
the app ended in the background and opened again (the words and the card
back), Back to the keys, the drawer, out. Then `native-best-guess.yaml`:
a described plot, its "Best guess" row arriving on top with the reason
under the focused guess, Right, Down and Up through it, and a second
description arriving after the focus went into the results, below the
title rows. Flow search-timing (`search-timing.yaml`) times Search: two
titles and two described plots, three times each, the next words 2.5 s
after the results; a test build logs each search's time from asking to the
frame that draws the results (tag `mn-search`, in the walk's logcat.txt).

The walk runs on GitHub, on the public copy's Linux runner: the workflow
`.github/workflows/android-tv-walk.yml` (`public/.github/workflows/` here)
builds the test APK (unit tests first), boots an API 34 Android TV emulator
at 1920 x 1080 and runs the named flows one after another
(`tv-android/scripts/walk.sh`), against the live server as a temporary test
user. Every flow signs in by link with that user's token
(`MAESTRO_E2E_ACCESS`) and the server's address (`MAESTRO_SERVER`). From
this server:

```bash
TV_WALK_FLOWS="native native-see-all" scripts/tv-android-walk.sh /tmp/tv-walk
```

It makes the user (and, for native-see-all, pins a shared list on its
Home), sets the run's secrets and variables on the public repository,
pushes this checkout's HEAD as a public snapshot to the branch
`tv-walk/<branch>`, which starts the run, waits, and opens the sealed
results into the folder: `result.txt` (one line per flow), each flow's
Maestro output, `shots/` and `logcat.txt`. At the end it removes the
secrets, the variables, the branch, the subtitles the walk found and the
user. Nothing of it runs on EAS.

`mobile/.maestro/tv/native-release.yaml` walks a release build the way a TV
is set up: the address typed, the code entered by the flow as a phone would,
"Who's watching?" and the PIN pad, then the same walk.
`native-release-extras.yaml` (a walk on EAS stopped at about 10 minutes, so
the release walk is two) signs in the same way and
goes through Favorite, Add to list, My lists, Up next at the end of an
episode and a kid's requests (`native-lists.yaml`); it expects The Office
S1E1 resumable near its end on the Grown-up profile. It needs a temporary
test account with a second profile called Grown-up (PIN 1234), a third
one called Kid (a kid's profile whose requests wait for a grown-up, no PIN)
and its username and password in `MAESTRO_TV_USER` and
`MAESTRO_TV_PASSWORD`. These two ran on EAS until 2026-12-06; the GitHub
walkthrough does not run them yet, since they need a password as well as a
token.

`mobile/.maestro/tv/mkv.yaml` (flow mkv) plays MKV files as they are: Rain Man (a 23 GB file with
its index at the end, FLAC, an E-AC-3 track and SubRip subtitles) starts as
the file (the info screen says Direct), seeks an hour in by a chapter and
plays on, shows the file's own subtitle, goes to HLS for the E-AC-3 track
(the emulator can't play it) and back to the file for FLAC, and offers
Resume at the right second on the title page; Hail, Caesar! shows the
subtitle file beside it over the file played as it is. The log's `mn-play`
lines name each stream's mode and file type.

`mobile/.maestro/tv/crash.yaml` (flow crash) crashes
the app on purpose and opens it again, which sends the report; the event
("Test crash from the TV walk") then shows in the collector.

The screenshots and the emulator's logcat come back sealed (the public
repository's artifacts are public), opened by the script.
