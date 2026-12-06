# Apps, Android TV, Apple TV and Kodi

| Device | App | Code |
|---|---|---|
| iPhone and iPad | Native, SwiftUI, played with AVPlayer | [`ios/`](https://github.com/ifedan-ed/movienight/tree/main/ios) |
| Android phones | Expo (React Native), played with mpv | [`mobile/`](https://github.com/ifedan-ed/movienight/tree/main/mobile) |
| Android TV | Native, Kotlin with Compose for TV, played with Media3 | [`tv-android/`](https://github.com/ifedan-ed/movienight/tree/main/tv-android) |
| Apple TV | Native, SwiftUI, played with tvOS's own player | [`ios/MovieNightTV`](https://github.com/ifedan-ed/movienight/tree/main/ios/MovieNightTV) |
| Kodi | An add-on that reports what you watch | [`kodi/`](https://github.com/ifedan-ed/movienight/tree/main/kodi) |

The iPhone, Apple TV, Android TV and Android phone apps are called Reelwise on screen, as are the website, the Kodi add-on and the Jellyfin plugin. All of them talk only to your Movie Night server. Profile → Signed-in devices lists every phone and TV of the account and signs any of them out; an app's own Sign out also signs its token out on the server. A phone or TV sign-in ends after 90 days unused, or a year after it was made. Every app shows "Who's watching?" with the PIN pad on an account with more than one profile ([Profiles](profiles.md)).

The apps report the device's time zone to your server when they start and when they come back to the front, so your days, "this year" and digest weeks follow where you are. To keep another zone whatever your devices are set to, pick it in Profile → Time zone; "Automatic (this device)" there follows the device again.

## iPhone and iPad

- Sign in with a username and password, through your sign-in page in a private sheet, or with a code approved on another device.
- Home, Search (titles, people, a described plot), Discover, title and season pages, people, lists, Watchlist, Favorites and Ratings.
- Requests for a film, a season or single episodes, followed to Available; Asked by a kid, answered with Request it or Say no.
- The player: exact seeks, audio and subtitle tracks, subtitle delay, Download subtitles, chapters, Skip intro and credits, picture in picture, AirPlay, and Up next at the end of an episode.
- Notifications, sent by your server straight to Apple: a request ready to watch, a new episode of a show you watch, a kid asking for a title, and a TV asking to sign in. Each kind can be switched off per profile in Profile → Notifications.
- Offline: answers are kept for a week, and changes wait on the phone until your server has them.

Building it yourself needs an Apple Developer account. On a Mac, run `ios/scripts/xcodegen.sh`, open `ios/MovieNight.xcodeproj`, and set your own team, bundle ID (`PRODUCT_BUNDLE_IDENTIFIER` in `ios/project.yml`) and host (`webcredentials:movies.example.com` in `ios/MovieNight/MovieNight.entitlements`). For notifications, make an APNs key for your team and put it in the server's `APNS_*` settings, with your bundle ID as `APNS_TOPIC` ([configuration](configuration.md#notifications)). For password autofill, put your team ID and bundle ID in `APPLE_APP_ID` (`ABCDE12345.com.example.movienight`). Details: [ios/README.md](https://github.com/ifedan-ed/movienight/blob/main/ios/README.md).

## Android phones

- Home, Search, Discover, lists, title and season pages, requests, and Profile.
- Play in the app's own player (mpv, on Android 8 and later; older phones play on the website), with Download subtitles.
- Offline: changes wait on the phone until your server has them.

Signing in: type your server's address on the first screen ("Your Reelwise address"). Where the server has password sign-in on, the app shows username and password fields; otherwise, or with the browser button under them, your sign-in page opens, and after you sign in you confirm "Sign in the app?" and you're back in the app. More in [Sign-in](sign-in.md#in-the-phone-app).

Building it yourself, with no Expo account: a quick APK on your own machine (signed with the debug key),

```sh
cd mobile
npm ci
npx expo prebuild -p android --clean
cd android && ./gradlew assembleRelease   # android/app/build/outputs/apk/release/
```

or a signed one with fastlane: `fastlane android phone` (repository root, `fastlane/Fastfile`) builds
it the way the release workflow does, and `.github/workflows/release.yml` runs it on GitHub's runners
with your keystore in the `release` environment's secrets. Set your own package (`android.package`)
in `mobile/app.json` first. Details: [mobile/README.md](https://github.com/ifedan-ed/movienight/blob/main/mobile/README.md).

### Over-the-air updates from your own server

Movie Night serves updates for your builds of the app, with the Expo
Updates protocol, so a JavaScript change reaches phones without a new
build and without Expo's update service. Every update is signed with your
key, and the app runs only updates that verify with the certificate built
into it.

1. Make a key and a certificate, and keep the key out of the repository:
   `npx expo-updates codesigning:generate --key-output-directory ~/mn-keys --certificate-output-directory certs --certificate-validity-duration-years 15 --certificate-common-name "My Movie Night"`.
2. In `mobile/app.json`, under `expo.updates`, set `url` to
   `https://<your server>/updates/manifest`, `codeSigningCertificate` to
   `./certs/certificate.pem` and `codeSigningMetadata` to
   `{"keyid": "main", "alg": "rsa-v1_5-sha256"}`, then build. The build
   sends its channel with every update request: the fastlane phone lane writes the `channel` you
   give it into the manifest after prebuild (`fastlane android phone channel:preview ...`).
3. Publish from `mobile/`:
   `scripts/publish-update.sh --stack /path/to/movienight --key ~/mn-keys/private-key.pem --channel preview --platform android --message "what changed"`.
   Until a phone with the build has asked once, add `--unseen-ok`.
   `docker compose exec api admin updates list` shows what is published
   and what phones ask for, and `--rollback` takes a bad update back.

## Android TV

- Sign in with a code, as with Jellyfin's Quick Connect, or with a username and password.
- Home with a spotlight on the focused title over rows of posters, Movies and Shows, My lists, and Profile.
- Search with its own on-screen keyboard. The D-pad moves between the keys and the results as you type, and Back works without pressing search.
- Describe a film into the remote's microphone and, with an AI endpoint set up, a "Best guess" row names it once the normal results are on screen.
- Back returns where you were: each row keeps its place, and the player resumes at the same second, even after Android has closed the app.
- Favourites, Watchlist and your own lists.
- Requests for a film, a whole season or single episodes.
- The player: audio and subtitle tracks, Download subtitles, subtitle delay, chapters, speed, an info screen, and Up next at the end of an episode.

Signing in: the first time, the TV asks for your server's address ("Reelwise address", https only). It then shows a code, like `ABCD-2345`, and a QR code. Scan the QR code with a phone signed in to the website and press Sign in, or type the code on the website at `/link` (Profile → Sign in a TV) or in a phone app (Profile → Sign in a TV). The TV signs in to that account a few seconds later. A code lasts 5 minutes and works once; the TV shows a new one by itself.

Building it yourself (JDK 17 and the Android SDK):

```sh
cd tv-android
./gradlew assembleRelease -PtvApplicationId=com.example.movienight.tv
```

Without the `MN_TV_KEYSTORE`, `MN_TV_KEYSTORE_PASSWORD`, `MN_TV_KEY_ALIAS` and `MN_TV_KEY_PASSWORD` environment variables the APK is signed with the debug key. Install it on the TV with `adb install`. Details: [tv-android/README.md](https://github.com/ifedan-ed/movienight/blob/main/tv-android/README.md).

## Apple TV

- Sign in with a code and its QR code, or with a username and password.
- Home with the focused title's picture behind the rows, Movies and Shows, Search with tvOS's own keyboard, My lists, and Profile.
- Describe a film with the Siri Remote's dictation and, with an AI endpoint set up, a "Best Guess" row names it once the normal results are on screen.
- Title, season and person pages; Watchlist, Favorite, Add to list; requests for a film, a season or one episode.
- tvOS's own player, with Movie Night's Subtitles menu (tracks, subtitles found online, the delay, Download subtitles), audio for a converted stream, speed, chapters, Skip intro, and Up next at the end of an episode.

It is the tvOS side of the iPhone app (the same bundle id and App Store app). Signing in works as on Android TV below the address step.

Building it yourself: on a Mac with Xcode, `ios/scripts/xcodegen.sh`, then open `ios/MovieNight.xcodeproj` and run the `MovieNightTV` scheme on an Apple TV or its simulator, with your own team and bundle id in `ios/project.yml`.

## Kodi

The Reelwise add-on puts what you finish in Kodi into your history.

1. Kodi: Settings → System → Add-ons → Unknown sources on.
2. Settings → File manager → Add source: `https://<your movie night>/kodi/`, named Reelwise.
3. Settings → Add-ons → Install from zip file → Reelwise → the zip.
4. Open the add-on: it shows a code like `ABCD-2345` for 10 minutes. Type it on the website in Profile → Kodi and other players → Connect a Kodi.

It reports a film or episode once 85% has played (adjustable), never anything under 5 minutes, and keeps reports that can't be sent until your server is back.

## Other apps

Profile → Kodi and other players → Other apps makes a personal token. Anything can then report a watch:

```http
POST /api/v1/scrobble
Authorization: Bearer mn_…
Content-Type: application/json

{"media_type": "movie", "tmdb_id": 603, "source": "kodi", "ref": "<your id for this play>"}
```
