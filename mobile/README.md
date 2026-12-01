# Movie Night for Android (and the Expo iPhone app)

The Android phone app for Movie Night, built with Expo (SDK 57) and Expo
Router. It talks only to your Movie Night server's API (`/api/v1`), the
same one the website uses, so what you do in one shows up in the other.

The same code builds the Expo iPhone app, which the App Store has until the
native iPhone app in [`../ios`](../ios) is released. Android TVs have their
own native app, in [`../tv-android`](../tv-android); this app's TV build is
no longer released ([Android TV](#android-tv)).

## What's in it

- Home: the hero, Up next and your rows.
- Search: titles, people, or a described film, with the AI's best guess
  when the server has one.
- Discover, and Lists with filters, list pages and the MDBList finder.
- Title pages with scores, ratings and comments. A show's Up next has that
  episode's own heart and stars.
- Season pages with episode ticks, hearts and stars. These like or rate one
  episode, not the show.
- Play, in the app's own player ([The player](#the-player)), at once: the
  library's copy when there is one, else Jellyfin's. On Android 7 a Play
  opens the website's player.
- A Watched tile that asks when (just now, yesterday, or a day on a
  calendar) and can undo a past watch.
- "Who's watching?" at each start and after signing in, on an account with
  more than one profile, with a PIN pad for a profile that has a PIN
  (`components/WhoIsWatching.tsx`, `lib/profiles.ts`).
- Profile: stats, Recently watched, Switch profile, Connect Jellyfin,
  subtitles (language and when they show), time zone, signed-in devices,
  and Sign in a TV (the code a TV
  shows). A kid's profile shows only its numbers, Switch profile and Sign
  out.

An episode in Recently watched, Continue watching or Up next opens its
season page (`/season/[id]/[n]` with the `episode` parameter), scrolled to
that episode and opened. The show's name there opens the show. The app has
no History screen; History is on the website.

### Profiles

`lib/profiles.ts` decides when "Who's watching?" shows: once per start of
the app and after each sign-in, when `GET /api/v1/profiles` lists more
than one; Profile → Switch profile opens it too. With no answer in 4
seconds (offline) the app carries on as the profile it was on. The (app)
layout keeps every other screen out of reach while it shows
(`Stack.Protected`). Picking posts `POST /api/v1/profiles/{id}/select`
with the PIN, if any; the server keeps the profile with the device token.
Before a switch the outbox is sent, and a switch waits while changes are
still waiting, so they land on the profile that made them. After a switch
the cache and title states are emptied, since they were the other
profile's. Avatars are drawn as the website draws them
(`components/Avatar.tsx`, a copy of `web/static/js/avatars.js`).

Up next also lists the next episode of a show you are watching when nobody
has it yet, as the website does. Such a card has no play button. It shows
the episode's name, "New" when it came out after you last watched the
show, and a Request button that asks Sonarr for that season only. Once
asked, the button gives way to how far that is: Requested, Downloading
with the percentage and time left, or Available until the library picks it
up, or "Asked a grown-up" for a kid's request. A kid's profile whose
requests are off sees "Not in the library" instead. An episode that is
downloaded keeps its Play button.

Every limit and timer in the app (cache, outbox, timeouts, updates) is in
[docs/limits.md](../docs/limits.md#phone-app).

## Signing in

1. The app opens `/app/connect` on your server in a sign-in sheet.
2. If you are signed out, that page sends the sheet to the server's
   `/signin` page or straight to your OIDC provider, and comes back when
   you are in.
3. You confirm. The page is valid for 10 minutes.
4. The page hands the app a one-time code, valid 5 minutes and usable once.
   The app swaps it for its own token. PKCE makes sure only the app that
   asked can swap the code.

The token is kept in the iOS Keychain or Android Keystore and sent as
`Authorization: Bearer mn_app_...`.

### On a TV: a code

The TV's own screen (`components/TVSignIn.tsx`) works as Jellyfin's
Quick Connect:

1. The TV asks `POST /api/v1/app/pair` for a code (`ABCD-2345`, 5 minutes,
   one use) and a polling secret, and shows the code with a QR code to
   `https://<server>/link?code=ABCD2345`.
2. Someone signed in enters it: the website's `/link` page, or Profile →
   Sign in a TV in the app (`/link`, which `movienight://link?code=` also
   opens). Both post it to `POST /api/v1/me/devices/pair` only when Sign in
   is pressed, never on opening the link.
3. The TV polls `POST /api/v1/app/pair/poll` every 3 seconds and gets its
   own `mn_app_` token, on the profile of whoever entered the code. A code
   that runs out is replaced by itself.

Beside the code are the accounts the TV has signed in to before, as tiles,
and Password. The TV keeps only who they were (`tv-accounts`: server,
username, the account's own profile's name, avatar and colour), never a
password or a token, so a tile asks for the password each time. Holding
select on a tile removes it. Every text field sits in the top half of the
screen, one step at a time, because the TV's keyboard covers the bottom
half; the keyboard's Next and Done move on. `lib/quickConnect.ts` holds the
shared rules and is unit-tested (`tests/quick-connect.test.cjs`).

### Username and password

This needs `PASSWORD_SIGNIN=true` on the server. The sign-in screen asks
`GET /api/v1/auth/methods` for the address typed, after a 400 ms pause.
When `password` is true, it shows username and password fields above the
browser button. The button carries the server's `OIDC_BUTTON_LABEL` and is
left out when OIDC isn't set up. The fields post to
`POST /api/v1/auth/password` and get the same kind of token. The server's
sentence shows under the fields: a wrong pair, a wait once the account's wrong
passwords earn one ("Too many tries. Wait 5 minutes."), or password
sign-in turned off. The app keeps the `known_device` card a password
sign-in returns (one per server, in the keychain) and sends it with the
next one, so the owner's phone keeps its own count of wrong passwords. With no answer, or an older
server, the app shows the browser sign-in only.

iOS offers the password saved for the site when three things line up:

- the fields carry `textContentType` and `autoComplete` for username and
  password;
- `app.json` has `ios.associatedDomains: ["webcredentials:movienight.example.com"]`.
  A build for another server names that server's host there;
- the server sets `APPLE_APP_ID` to your Apple team id and this
  `bundleIdentifier`, for example `ABCDE12345.com.example.movienight`. It
  then answers `/.well-known/apple-app-site-association`. Without it there
  is no autofill.

The entitlement is native. It reaches phones only with a new build, not an
over-the-air update.

### The sign-in sheet

On iPhone the sheet is private (`preferEphemeralSession`). It shares no
cookies with Safari, so every sign-in asks for the provider login and Sign
out really signs out. Don't add `prompt=login` instead: on one Authentik
install it sent other apps into a loop of sign-in codes. On Android the
sign-in tab is Chrome's and shares its cookies. To sign in as someone else
there, sign out of the provider in Chrome first.

### Devices

Profile → Signed-in devices, in the app, lists every phone and Kodi of the
account and signs any of them out. The website's Profile → Kodi and other
players lists only the Kodis.

Signing out clears everything that phone kept of the person: the token,
the cache, changes still waiting to sync, and the Home badges. This happens
whether the phone signs out itself, another phone signs it out, or its
token runs out. The next person to sign in on it starts clean.

A device token, the phone's or a Kodi's, runs out after 90 days unused and
a year after sign-in. A device that ran out is deleted when it is next used
and whenever Signed-in devices is opened, so the list shows only devices
that still work. An admin signs out every device of one person with
`docker compose exec api admin devices signout <username>`.

## Offline, syncing and updates

- Offline: what the server said is kept on the phone for a week, so the app
  opens at once and works without a connection. A screen counts as fresh
  for 60 seconds. The app refreshes what's on screen every 60 seconds while
  it is open, when it comes to the front and when the connection comes back.
- Changes wait in an outbox until the server has them: watchlist,
  favourites, ratings, lists, watched, episode ticks, hearts and ratings.
  They are sent in order and retried after 2 seconds,
  then less often, up to once a minute. They never expire. A change the
  server refuses for good, such as a 4xx other than 401, 408 or 429, is
  dropped. A request with no answer in 20 seconds counts as offline.
- Over-the-air updates: at start the splash asks Expo for 1.5 seconds and
  downloads for up to 10, then restarts on the update. A slower one goes in
  at the next start. An update that is waiting when the app comes back
  after 5 minutes or more goes in at once, but only on a tab's own page
  with nothing in progress: no open sheet, no change
  still sending. They come from the Movie Night server itself
  (`updates.url` in `app.json`), signed, and the app takes only updates
  that verify with `certs/updates-certificate.crt`. Builds installed
  before this got them from EAS Update.
  How to publish one: see Releasing below.

## The player

Play here opens `/watch/[media]/[id]` (with `season` and `episode` for a
show): the title in landscape, full screen, played by mpv. It uses the same
watch API as the website's player and behaves the same way:

- `POST /api/v1/title/{media}/{id}/watch` starts a play. The app says it can
  play every container and codec in the server's list, MKV, DTS and TrueHD
  included, so the server (or Jellyfin) sends the file as it is whenever
  it can. Playing the file is also what makes seeking exact: mpv seeks by
  the file's own index. HLS is left for what has to be converted (a
  Quality choice, a burnt-in picture subtitle, a codec mpv isn't offered).
  An HLS copy of an MKV would cut only at the file's keyframes while its
  playlist says 6 s a segment, and a seek in it can land a minute off.
  The server must know mkv, dts and truehd (an older one refuses the
  request), so it is deployed before an update with these reaches phones.
- The stream comes from Movie Night's proxy (`/api/v1/stream/{ticket}/...`)
  with the app's token in the request headers.
- `POST /api/v1/watch/report` gets a start, a progress report every 10
  seconds, pauses and a stop. A stop near the end records the watch.
- Audio tracks: mpv switches between the file's own tracks without a new
  stream. With HLS the server makes a new stream with the chosen track.
- Subtitles: when the file itself plays, mpv shows its embedded tracks,
  styled ASS and picture subtitles included. Other subtitles, and every
  subtitle with HLS, load from the proxy as files. With HLS a picture
  subtitle is burnt into the video by Jellyfin, as on the website.
- Seeking: every seek is exact (mpv's `+exact`), so back and forward 10
  seconds move exactly 10 seconds even where keyframes are far apart. The
  seek bar seeks once, when the finger lifts. Until mpv gets there the bar
  and the time hold the target (at most 10 seconds, `SEEK_HOLD_MS` in
  `lib/player/logic.ts`), and a second press of ±10 seconds counts from
  where the first was going.
- Controls: back and forward 10 seconds, the seek bar with chapter marks,
  subtitles with delay and size, audio, speed, picture (fit, fill,
  stretch, zoom), aspect, chapters, Skip intro and Skip credits from
  Jellyfin's segments, the resume prompt, the next episode, and a lock
  that ignores touches until you unlock.
- Download subtitles, at the end of the subtitle menu, as on the website:
  the profile's language (or another), the results best first (Match, HI
  and MT marked), machine-translated ones only on request. A pick shows at
  once while the film plays on and is kept as a track of the file for the
  household; a bin removes one. The title's next play starts with the last
  pick.
- The subtitle delay is kept per title (and, for a subtitle found online,
  on the server, so every device gets it) and the subtitle size for all of
  them, as the website does. Both are cleared at sign-out.
- The screen stays awake while a film plays. Going to the background
  pauses it. A call or another app's sound pauses it too, and a short one
  resumes it afterwards.
- A stream that fails gets one fresh stream from the same second; a second
  failure is shown with a Back button.

The player needs Android 8 or later. On an older Android phone, Play opens
the website's player instead.

### mpv in the app

The player is a local Expo module in `modules/mpv-player`:

- `src/MpvView.tsx` is the `<MpvView>` component. Its ref has `load(url,
  headers, start)`, `play`, `pause`, `seek`, `setAudioTrack`,
  `setSubtitleTrack`, `addSubtitle` (mpv's `sub-add`), `setSubtitleDelay`,
  `setSubtitleScale`, `setSpeed`, `setAspect`
  (`video-aspect-override`), `setPanscan`, `setZoom` (`video-zoom`),
  `setKeepAspect`, `setChapter`, `stop`, and `command` and `setProperty`
  for anything else. Its events are `onLoad`, `onProgress` (at most every
  500 ms), `onPlayback`, `onBuffering`, `onEnded`, `onTracks`,
  `onChapters` and `onError`. Hardware decoding is `hwdec=auto-safe`.
- The native side only loads files, runs commands and sets properties.
  What each control means in mpv's terms is written once, in TypeScript.
- `app.plugin.js` is the config plugin. `expo prebuild` sets everything up,
  and `android/` and `ios/` stay generated.

On Android the module uses libmpv from
[libmpv-android](https://github.com/jarnedemeulemeester/libmpv-android)
(`dev.jdtech.mpv:libmpv` on Maven Central). It is built with
mpv-android's build scripts, and Findroid plays with it. The app pins
1.0.0: 1.1.0 needs compileSdk 37, and Expo SDK 57 builds with 36. mpv draws into a
SurfaceView. The library needs Android 8, so the config plugin lets the
app keep its own minimum and the app offers Play here from Android 8 only.
Both React Native and libmpv ship `libc++_shared.so`; the plugin keeps
libmpv's, the newer one (React Native's, from NDK r27, lacks symbols libmpv
needs, and libmpv then fails to load: a black player). The newest copy also
serves the libraries built with older NDKs. `tests/mpv-plugin.test.cjs`
keeps the plugin's copy of the libmpv version the same as the module's.
HTTPS is checked against the phone's own trusted
certificates, user-added ones included, so a server with its own CA works.

On iPhone the module uses [MPVKit](https://github.com/mpvkit/MPVKit)'s
prebuilt libmpv and FFmpeg (the LGPL build). MPVKit ships only as a Swift
package, which links badly into an Expo app's static pods, so the pod
fetches the same release files at `pod install`, checks them against the
SHA-256 sums in `ios/mpvkit.json` (copied from MPVKit's `Package.swift`)
and links them as vendored frameworks. That is about 350 MB per build.
They land in `ios/vendor`, which `.fingerprintignore` leaves out of the
runtime fingerprint: the pinned list in `mpvkit.json` already counts, and
counting the download made a build's runtime differ from the one EAS
computed before `pod install`.
mpv draws with Metal through MoltenVK, as MPVKit's demo does. HTTPS is
checked against Mozilla's root certificates (`ios/cacert.pem`, from
curl.se), because FFmpeg's TLS can't read the iPhone's trust store. A
server with a private CA therefore can't play here on an iPhone.

To move to a newer MPVKit, copy the names, URLs and sums of the LGPL
product's frameworks from its `Package.swift` into `ios/mpvkit.json` and
change `version` there.

### Licences

Movie Night is AGPL-3.0. The player brings in:

| Part | Licence |
|---|---|
| mpv | GPL-2.0-or-later in the Android build, LGPL-2.1-or-later in MPVKit's LGPL build |
| FFmpeg | GPL-3.0-or-later in the Android build, LGPL-2.1-or-later in MPVKit's |
| libmpv-android (the Android build) | its scripts are MIT; the library as a whole is GPL-3.0-or-later |
| MPVKit (the iPhone build) | LGPL-3.0 |
| libass, FreeType, HarfBuzz, FriBidi, dav1d, libplacebo, MoltenVK, GnuTLS, OpenSSL and the rest | each its own free licence, all compatible with the AGPL |
| Mozilla's root certificates (`ios/cacert.pem`) | MPL-2.0 |

GPL-3.0 and AGPL-3.0 code may be combined, so the app as a whole stays
AGPL-3.0. Its full source is this repository.

### What only a device can check

Type checks, lint, the unit tests (`tests/player-logic.test.cjs`) and
`expo prebuild` run here. The native code only runs on a phone: video and
sound, hardware decoding, track switching, subtitles, the lock,
background and return, audio focus, and the D-pad on a TV.

## Android TV

TVs have the native Android TV app in [`../tv-android`](../tv-android)
(Jetpack Compose for TV and Media3; [docs/tv-design.md](../docs/tv-design.md)),
released as 2.1.5: the APK at `/tv` and Google Play's Android TV track. It
installs over this app's TV build, which is no longer released. What
follows describes that build, whose code is still here.

One app, one codebase. A TV build is the same project built with
`EXPO_TV=1`, which `@react-native-tvos/config-tv` turns into a TV app: the
Leanback launcher entry, the banner (`assets/tv-banner.png`, 320 by 180),
no need for a touchscreen, and `android.software.leanback` required, which
Google Play's Android TV track insists on. `app.config.js` sets that last one
(config-tv's `androidTVRequired`) for the TV build only; the phone and
iPhone builds get `app.json` as it is (`tests/tv-manifest.test.cjs`). `react-native` is
[react-native-tvos](https://github.com/react-native-tvos/react-native-tvos)
for phones and TVs alike, as Expo asks for TV support from SDK 56 on. It
behaves as React Native on a phone. `overrides` in `package.json` keeps
npm from installing a second React Native next to it.

On a TV `Platform.isTV` is true; phones never take the TV branches:

- Buttons, chips, tiles and cards show a focus ring under the D-pad, and
  a focused card grows a little.
- Home has a wide, short hero with the next slide in view, and about
  seven posters to a row.
- On a title page the focus starts on Play.
- Signing in is its own screen: a code to enter on a phone, and account
  tiles ([On a TV: a code](#on-a-tv-a-code)).
- In the player, left and right jump 10 seconds while the controls are
  hidden, play/pause pauses, and any other key brings the controls back
  with the focus on Play. Back closes a menu, then hides the controls,
  then leaves. Skip intro takes the focus when it appears.

Build it with the `android-tv` profile (an APK, like `preview`):

```bash
npx eas-cli@latest build -p android --profile android-tv
```

For Google Play, `android-tv-production` builds the same TV app as an app
bundle (AAB), signed with the production key and numbered from the same
version code count as the phone build, so the two never share a number:

```bash
npx eas-cli@latest build -p android --profile production             # phones
npx eas-cli@latest build -p android --profile android-tv-production  # TVs
```

Both went into the one Play listing. Its Android TV track now carries the
native app instead, with version codes from 1001
([tv-android/README.md](../tv-android/README.md#google-play)).

To try it locally: `EXPO_TV=1 npx expo prebuild --clean -p android`, then
`npx expo run:android` on an Android TV emulator. Run
`npx expo prebuild --clean` again without `EXPO_TV` before a phone build.

## Privacy, support and accounts

The App Store listing links to `/privacy` and `/support` on the server.
Movie Night doesn't serve them: the reverse proxy serves static pages
there. There is no Delete account button. People ask the admin, who
deletes the account as described in
[Deleting someone](../docs/operations.md#deleting-someone).

## Crash reports

When the server has `ERROR_REPORTS_APP_DSN` set, the app sends its
JavaScript errors there with `@sentry/react-native`. It learns this from
`GET /api/v1/auth/methods`, for the signed-in server or for the address
typed on the sign-in screen. Reports go to the Movie Night server
(`/api/v1/errors/app`), never straight to the collector, and the app holds
no collector key. They carry the error, its stack, the OS and app version,
and no person, token or query string. Development builds report nothing.

Native crashes are not reported: the native SDK would send them directly
to a DSN, so it is never started. Source maps and debug symbols are not
uploaded either, since that needs an auth token in the build. Stack traces
therefore point into the bundled JavaScript. `SENTRY_DISABLE_AUTO_UPLOAD`
is set in `eas.json` so the Sentry config plugin's upload step is skipped.

The SDK has native code, so the first version with it needs a new store
build; an over-the-air update can't add it.

## Developing

```bash
npm install
npx expo start          # then press i / a, or scan with Expo Go
npm run typecheck       # tsc --noEmit
npm run lint            # expo lint
npx expo-doctor         # dependency and config checks
npm run types           # regenerate src/lib/openapi.d.ts from ../docs/openapi.json
```

`npm run types` reads `../docs/openapi.json`. After an API change,
regenerate that from the server first ([server/README.md](../server/README.md#commands),
`api -openapi`).

Expo Go signs in through an `exp://` address. The server refuses those
unless its `.env` has `APP_DEV_REDIRECTS=true`. That is for development
only, and the PKCE check still applies.

Install packages with `npm install` or `npx expo install <package>` in this
folder only. Never symlink or copy `node_modules` from another checkout. A
nested `node_modules/node_modules` puts two copies of React and expo-router
into an over-the-air bundle.

The web build (`npx expo export --platform web`) is only for checking
screens in a browser. On the web, use the website at `/`.

## Building

Builds use EAS (`npx eas-cli@latest build`), which needs an Expo account,
and for iPhone an Apple Developer account. `ios/` and `android/` are
generated from `app.json` (Continuous Native Generation). Don't edit them
by hand.

- Android: `npx eas-cli@latest build -p android --profile preview` gives an
  APK you can install directly.
- Android TV: the native app, built from this folder's `tv-native*`
  profiles ([tv-android/README.md](../tv-android/README.md#building)).
- iPhone: the native app, built from this folder's `ios-native*` profiles
  ([ios/README.md](../ios/README.md#building)). The Expo iPhone app was
  built with `npx eas-cli@latest build -p ios`, then
  `npx eas-cli@latest submit -p ios`.

Bundle ID and package: `com.example.movienight`. URL scheme:
`movienight://`.

## Releasing

Build with EAS as above. A JavaScript-only change can go out over the air with
`npx eas-cli@latest update --channel production`; it reaches only installed builds whose runtime
version matches (`runtimeVersion` in `app.json`).
