# Android TV design

the owner, 2026-11-27: the TV app should be built differently from the ground
up, with a native feel and no phone options (Infuse, VLC, Swiftfin,
Jellyfin). The phone and iPhone apps keep theirs. This page records the
choice, what was wrong with the TV app, and how the new one is checked.

## The choice: a native Android TV app

Two ways were weighed:

| | (a) Native Android TV app | (b) A TV UI inside the Expo app (react-native-tvos) |
|---|---|---|
| Feel | Jetpack Compose for TV and androidx.tv Material: the components, focus and motion Google's own TV apps use | React Native views made to look like TV; focus is Android's focus search through React Native's own layer |
| Focus | Compose's focus system: focus restoring per row, `focusRestorer`, predictable D-pad movement, no lost focus after a screen change | Works, but needs hand-made guides (`TVFocusGuideView`, preferred focus) and breaks in corner cases (a remounted screen, a list recycled under the focus) |
| Player | Media3 ExoPlayer: hardware decoding, audio passthrough (AC-3, E-AC-3, DTS on a receiver), the TV's own MediaSession (remote keys, Google Assistant), frame-rate matching, track selection built in | libmpv in a SurfaceView: plays nearly anything and decodes through MediaCodec, but draws through its own renderer, has no MediaSession (the TV's media keys, the Assistant), and its C++ runtime clashed with React Native's (below) |
| Effort | A new app: sign-in by code, profiles, Home, title, episodes, search, player, reports. About the size of the TV part of the Expo app | Smaller: the API layer exists; but every screen still has to be built for TV anyway |
| Updates | A new APK or Play release for every change (no over-the-air updates) | Over-the-air JavaScript updates on channel android-tv |
| Google Play | Same package (`com.example.movienight`) is possible: Play takes a separate TV bundle in the same listing, signed with the same upload key, with its own version codes. **the owner's call before anything is published** (see below) | Already in the listing's TV form factor |

The choice is (a). What the owner asked for is a native feel, and only (a)
gives it fully: the system's own TV components and focus, and the system's
own player. The cost is no over-the-air updates for the TV, which matters
less on a TV than on a phone, and building the screens again, which (b)
needed as well. It lives in `tv-android/` in this repository, its own Gradle
build, talking to the same Movie Night API as the phone app; nothing on the
server changes.

What it was first built with:

- Sign-in by code (Quick Connect, entered on a phone or the website) or
  username and password; the server address typed once.
- "Who's watching?" with PINs.
- Home: a spotlight on the focused title and rows (the same rows as the
  website's Home rows setting); Continue watching plays at once.
- Search, Movies and Shows (Discover), My lists.
- A title page: Resume or Play first, Start over, Watchlist; a show's
  seasons and episodes.
- The player: Movie Night's own stream (`POST /watch`, the media service's
  direct file or HLS, the same path the website and phone players use),
  played by Media3 with the codecs this TV decodes or passes through
  reported to the server, so it sends the file as it is when the TV can play
  it and HLS otherwise; resume, progress reports, subtitles and audio chosen
  in the player.

No Infuse, VLC, Swiftfin, Outplayer, Jellyfin or any other hand-off, no
ratings, comments or settings: those stay on the phone and the website.

Added since, up to 2.1.5 (released 2026-11-29): its own on-screen search
keyboard, Back returning where you were (rows keep their place, the player
resumes, also after Android ends the app), Up next at the end of an
episode, favourites and lists, and requests for a film, a whole season or
single episodes.

2.2.0 (built, not yet released) plays MKV files as they are, as the
phone's mpv does and as Jellyfin's TV app does. Media3 reads Matroska
itself, so a play or a seek starts at once: no ffmpeg run on the media
service, no first segment to wait for. Until then every MKV, which is
most of the library, was copied into HLS. MKV had been kept on HLS because
Media3 was thought to seek badly in files whose index (cues) is at the
end. That is where mkvmerge and ffmpeg put it, but they point to it from
the file's head, and Media3 reads it from there: the walk seeks an hour
into Rain Man, a 23 GB file with its index at the end, and lands on the
second. The server still sends HLS when the TV can't take something in the
file: a default sound it can't decode or pass through (DTS or TrueHD
without a receiver, converted to AAC), another audio track it can't play
(asked for in the player), or a picture subtitle to burn in. A file with
no index at all can't seek, so the player swaps it for HLS from the same
second. Text subtitles, from the file or beside it, are drawn by the app
as before. Each Media3 read of a file has its own HTTP/1.1 connection: on
the media host's shared HTTP/2 connection the paused read of the film held
up the subtitle file behind it, and no line ever showed.

Walked on the Android TV emulator by `mobile/.maestro/tv/mkv.yaml`
(2026-12-04, a temporary test user):

| | |
|---|---|
| ![Seek](tv/mkv-03-after-seek.jpg) | ![Subtitle](tv/mkv-04-file-subtitle.jpg) |
| Rain Man played as the file, an hour in by a chapter | The file's own SubRip track over the file |
| ![HLS](tv/mkv-05-eac3-hls.jpg) | ![Beside](tv/mkv-10-external-info.jpg) |
| The E-AC-3 track the emulator can't play: HLS, converted to AAC | Hail, Caesar!: the subtitle file beside it, the stream Direct |

### Google Play and the package name

the owner chose (2026-11-28): the native app replaces the TV app under the same
package, `com.example.movienight`, and `/tv` points at it. How it is set up
is in [tv-android/README.md](https://github.com/ifedan-ed/movienight/blob/main/tv-android/README.md#google-play). 2.1.5 is
the APK at `/tv` and on Google Play's Android TV track; 2.2.0 is next. The
options as they were weighed:

The Play listing `com.example.movienight` has a TV form factor with the
Expo TV bundle. The native app can keep that package name and replace it:
Play lets one listing carry a TV bundle that is a different app from the
phone bundle, as long as it has the same package name, is signed with the
same upload key (the EAS keystore) and uses its own version codes (above the
phone's). Installs of the current TV APK update in place only if the native
APK is signed with the same key. The other way is a new package (for example
`com.example.movienight.tv`) in a listing of its own, which leaves the old TV
app installed beside it. Nothing is published until the owner chooses.

### The Expo app

The Expo app keeps its phone and iPhone screens as they are. Its TV build
is no longer released: the native app replaced it at `/tv` and on Play's TV
track, and installs over it. One fix from this
work stays in it, because it matters for the Android phone app as much as
the TV: the player module now packs libmpv's own C++ runtime (below), so
"Play here" plays on Android again.

## Before (2026-11-27)

The phone app on a TV, walked by remote on the Android TV emulator
(1920 x 1080, `.eas/workflows/tv-walk-rerun.yml`):

| | |
|---|---|
| ![Home](tv/before-01-home.jpg) | ![Home, focus moved right](tv/before-02-home-focus.jpg) |
| Home: the phone's hero slides and a bottom tab bar | One step right: the first slide went blank, the next one half off screen |
| ![Search](tv/before-04-search.jpg) | ![Profile](tv/before-06-profile.jpg) |
| Search: phone segments and links | Profile: Jellyfin prompts, phone settings |
| ![Title](tv/before-08-title.jpg) | ![Play](tv/before-09-after-play.jpg) |
| A title: a phone page, Play below the fold | Play: the phone's sheet, Play here / Connect Jellyfin / Open in Jellyfin |
| ![Player](tv/before-10-player.jpg) | |
| Play here: a black screen, no controls, no error | |

What was broken:

- The player never started on Android. `libmpv.so` failed to load:
  `dlopen failed: cannot locate symbol std::__from_chars_floating_point<float>`
  (logcat, `E/MpvView: libmpv did not start`). libmpv and React Native each
  ship `libc++_shared.so`; Gradle keeps one (`pickFirsts`), and it kept React
  Native's, from NDK r27, which lacks what libmpv (built with a newer NDK)
  needs. The same packaging is in the Android phone build. The server side
  was fine: `POST /watch` answered 200 and the HLS stream (h264 copied, DTS
  to AAC) downloaded at full speed by hand.
- The failure was silent: the native view sent its error from its
  constructor, before React listened, so the player stayed black with no
  message and no way out but Back.
- Play opened the phone's player sheet (Play here, VLC, Infuse, Connect
  Jellyfin, Open in Jellyfin) instead of playing.
- Those outside players (VLC, Infuse, Outplayer, ...) get a Jellyfin
  address with `api_key=` in it (server/internal/playback/play.go). Jellyfin
  here has legacy authorization off, so it answers such an address with 401:
  the hand-off fails on phones too. Checked by hand: the same key works in an
  `Authorization: MediaBrowser Token=` header (200) and not as `api_key=` or
  `X-Emby-Token` (401). Fixed on main separately (2072778: ticketed stream
  links instead of `api_key`); the TV has no hand-off at all.
- Then "Resume from ...?" as a second question.
- Phone layout everywhere: bottom tab bar, a phone hero carousel whose
  slides go blank under the focus, lists and segmented controls, text sized
  for a hand, settings and Jellyfin prompts, rating and comment forms.
- The player's controls were the phone's: a Back button and a lock on
  screen, a seek bar only a finger can use.

After the runtime fix, the same Expo TV build plays the same film on the
emulator (the film's opening logos, mpv's log shows HLS opened, h264 on the
hardware decoder, AAC):

![The Expo player after the fix](tv/expo-mpv-playing-after-fix.jpg)

## The native app (tv-android/)

See [tv-android/README.md](https://github.com/ifedan-ed/movienight/blob/main/tv-android/README.md) for the code's layout,
building and testing. The screens:

Walked by remote on the Android TV emulator (1920 x 1080) by
`mobile/.maestro/tv/native.yaml`, against the live server as the screenshot
user, playing The Martian from Movie Night's own library (MKV, h264 with
DTS: the server copies the video into HLS and converts the DTS, which this
emulator can't decode, to AAC). The walk starts the film over, so the
subtitle check lands on a stretch of dialogue.

| | |
|---|---|
| ![Address](tv/native-01-address.jpg) | ![Home](tv/native-02-home.jpg) |
| The address, typed once | Home: the spotlight follows the focus |
| ![Rows](tv/native-04-home-rows.jpg) | ![Drawer](tv/native-05-drawer.jpg) |
| Rows of posters; the focused one grows with a white ring | Back on a page opens the drawer; Back there leaves the app |
| ![Search](tv/search-keyboard.jpg) | ![Movies](tv/native-08-movies.jpg) |
| Search: keys on the left, results on the right as you type; the D-pad moves between them | Movies (and Shows): sort and genre, a grid |
| ![Profile](tv/native-11-profile.jpg) | ![Episodes](tv/native-13-episodes.jpg) |
| Profile: who, sign out (Switch profile with more than one) | A show: seasons and episodes; Request when no library has it |
| ![Title](tv/native-14-title.jpg) | ![Player](tv/native-16-controls.jpg) |
| A title: Resume focused, with what is left | Playing: the panel (title, badges, clock, Ends at, seek bar, controls) |
| ![Paused](tv/native-17-paused.jpg) | ![Info](tv/player-info.jpg) |
| Paused: the picture dims, the plot shows | Up: the info screen (plot, cast, the file) |
| ![Subtitles](tv/player-subtitles-menu.jpg) | ![Download](tv/player-download-results.jpg) |
| The subtitle menu: tracks, delay, Download subtitles | Download subtitles: the results, best first |
| ![Downloaded](tv/player-downloaded.jpg) | ![Paused with a line](tv/player-paused-subtitle.jpg) |
| The pick shows at once; the film plays on | Paused 30 s: the same line, raised above the panel |
| ![Delay](tv/player-delay.jpg) | ![Removed](tv/player-removed.jpg) |
| The delay, +0.3 s, saved on the server | Removed for everyone; subtitles off |
| ![720p](tv/player-720-paused.jpg) | ![Back](tv/native-21-back-to-title.jpg) |
| The paused panel at 720p | Back from the player: the title again |

The release build (signed with the store key, `tv-native-release`) is
walked the way a TV is set up (`native-release.yaml`): the address typed,
the code entered by the flow as a phone would, "Who's watching?" and the PIN
pad, then the same walk, at 1080p and at 720p:

| | |
|---|---|
| ![Code](tv/native-rel-code.jpg) | ![Who](tv/native-rel-who.jpg) |
| Sign in with a code (or the QR code, or a password) | Who's watching? |
| ![PIN](tv/native-rel-pin.jpg) | ![720p](tv/native-720-home-rows.jpg) |
| The PIN pad, by remote | Home at 720p: the focused row at the top, whole |

What the walkthrough checks besides the screenshots: no screen mentions
Jellyfin, VLC or Infuse; Play goes straight into the player; the position
read twice a few seconds apart has moved; after OK on pause it holds; the
play/pause key plays again; the info screen opens and closes; Download
subtitles finds results and the best one shows at once; the delay moves
three tenths; the subtitle is removed again; Back returns to the title page.
In a test build the line on screen is read through a 30-second pause, and
the emulator's log (tag `mn-sync`) has every line drawn with its position
and each new HLS reader's first frame beside the playlist's time. The server's log
shows the player's reports (`POST /api/v1/watch/report`, every 10 seconds,
200).

Before releasing, on a real TV: hardware decoding of HEVC and 4K, audio
passthrough to a receiver, and the remote's own media keys (the emulator has
none of these).

## Apple TV (2026-12-04)

The Apple TV app is native too: SwiftUI in `ios/MovieNightTV`, the tvOS
target of the iPhone app's Xcode project, on the same package and the same
player engine (`PlayerModel`). This Android TV app is its feature
reference (sign-in by code, profiles and PINs, Home's spotlight and rows,
Movies and Shows, Search, title, season and person pages, lists,
requests, the player's subtitles, audio, speed, chapters and Up next), but
it follows tvOS rather than copying these screens: the tab bar along the
top, the card buttons' lift under the focus, tvOS's own search keyboard,
and tvOS's own player with Movie Night's menus added to its transport bar
(so the Siri Remote scrubs and skips as in every other film app on the TV,
and the TV matches the film's frame rate). How it is laid out, built and
walked: [ios/README.md](https://github.com/ifedan-ed/movienight/blob/main/ios/README.md#apple-tv).

