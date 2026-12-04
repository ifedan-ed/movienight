<p align="center"><img src="docs/images/icon.png" width="96" alt=""></p>

<h1 align="center">Movie Night</h1>

<p align="center">
A self-hosted film and TV tracker that plays your own films and shows.<br>
History, ratings, lists, requests and what to watch next, on the web, iPhone, Android, Android TV, Apple TV, Kodi and Jellyfin.
</p>

<p align="center">
<a href="https://ifedan-ed.github.io/movienight/">Documentation</a> ·
<a href="https://ifedan-ed.github.io/movienight/self-hosting/">Self-hosting guide</a> ·
<a href="docs/configuration.md">Configuration</a>
</p>

<p align="center">
<img src="docs/images/phone-01-home.jpg" width="24%" alt="Home">
<img src="docs/images/phone-02-discover.jpg" width="24%" alt="Discover">
<img src="docs/images/phone-04-search.jpg" width="24%" alt="Search">
</p>
<p align="center"><sub>The screenshots use a made-up demo catalog. Every title and picture in them is invented.</sub></p>

## Get started

You need a Linux server with Docker and Compose (on Debian or Ubuntu: `curl -fsSL https://get.docker.com | sh`), a free [TMDB API key](https://www.themoviedb.org/settings/api), and a domain with a reverse proxy for TLS. The image runs on amd64 and arm64. A server with only IPv6 needs [two more settings](https://ifedan-ed.github.io/movienight/self-hosting/#ipv6-only-servers) before the first start.

```sh
mkdir movienight && cd movienight
curl -fsSLO https://raw.githubusercontent.com/ifedan-ed/movienight/main/compose/docker-compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/ifedan-ed/movienight/main/compose/.env.example
chmod 600 .env && nano .env    # your address, username, TMDB key, media folder and four secrets (openssl rand -hex 32)
docker compose up -d
docker compose exec api admin user add yourname --name "Your Name"   # your OWNER_USERNAME: the admin
```

Point your reverse proxy at `127.0.0.1:8137`, open your address and sign in. To try it without a domain first, see [step 3 of the guide](https://ifedan-ed.github.io/movienight/self-hosting/#3-put-it-behind-your-reverse-proxy). Under Profile, Libraries, add your film and show folders (`/media/...`).

Optional parts, each switched on in `.env`: [Jellyfin](https://ifedan-ed.github.io/movienight/jellyfin/), [the media service on another machine](https://ifedan-ed.github.io/movienight/self-hosting/#the-media-service-on-another-machine), [OIDC sign-in](https://ifedan-ed.github.io/movienight/sign-in/), [requests to Radarr and Sonarr](https://ifedan-ed.github.io/movienight/requests/), and iPhone notifications ([configuration](docs/configuration.md#notifications)). The [self-hosting guide](https://ifedan-ed.github.io/movienight/self-hosting/) has every step.

To upgrade: `docker compose pull && docker compose up -d`.

## What it does

- A watch diary for each person: films and episodes watched, ratings from 1 to 10 with a short comment, a watchlist, favourites, liked and rated episodes, and their own lists.
- Shows ticked off season by season, with what's up next in everything you follow.
- Home rows like a media center's: Up next, new on the server, your watchlist, trending, coming soon, "Because you watched", and AI-picked rows if you set up a model.
- Search by title, person or a described plot ("the one where a robot sings to sleeping passengers"). A model can add its best guess.
- Media libraries: point it at your film and show folders. It matches each file to TMDB from its name, finds the subtitle files beside it, and rescans every 30 minutes and soon after Radarr or Sonarr imports a file.
- Play here, in the browser: the file as it is, remuxed, or converted when the browser can't play it, with audio and subtitle tracks, styled subtitles, subtitle delay, speed, chapters, Skip intro and resume. It reads minutes ahead on a good connection. The watch is recorded at the end.
- Jellyfin, optional: the library syncs, plays come into each person's history, and ticks are sent back. A play Jellyfin has no date for is listed in Profile, to add with a date or to mark as not watched.
- Subtitles from OpenSubtitles, SubDL, SubSource, Jimaku, Podnapisi and Addic7ed (through Gestdown), searched from the player. The one made for your file comes first, and a picked one stays as a track for everyone. These sites hold subtitles their users uploaded, and each has its own terms.
- Jellyfin, and Infuse or Kodi connected to it, stay in step both ways: their plays and resume points come into Movie Night, and what you watch in Movie Night reaches Jellyfin.
- Requests straight to Radarr and Sonarr (a film, a whole show, a season or single episodes), followed from requested to downloading to available.
- A website you can install as an app, a native iPhone app, an Android app, a native Android TV app, a native Apple TV app, a Kodi add-on and a Jellyfin plugin, all talking to your server.
- The iPhone app: its own player with picture in picture and AirPlay, Up next at the end of an episode, requests down to single episodes, and notifications sent by your server straight to Apple (a request ready, a new episode, a kid asking for a title, a TV asking to sign in), each switched off per profile.
- The Android TV app: its own on-screen search keyboard (the D-pad moves between keys and results), Back returning where you were and the player resuming, Up next at the end of an episode, favourites and lists, requests, profiles, and subtitle search.
- The Apple TV app: tvOS's own player with the app's subtitle menu (tracks, subtitles found online, the delay, Download subtitles), chapters and Up next; Home, Movies, Shows, Search with tvOS's keyboard, My lists, requests and profiles; sign-in with a code and its QR code.
- Sign-in with a username and password, any OIDC provider (Authentik, Keycloak, Pocket ID and others), or both. The phone apps offer the same, with password autofill on iPhone, and a TV signs in with a code. Sessions live on the server, so signing out ends them.
- Each person's own time zone, reported by their browser or phone or picked in Profile. Their days, "this year", Home's rows and their digest emails follow it.
- No ads, analytics or tracking. The data stays on your server, and everyone can download theirs.

Movie Night plays only files you already have: the folders you point its libraries at, and a Jellyfin server you control if you connect one. It does not host, download or index films or TV for anyone else. It keeps what your people enter and reads titles and artwork from [TMDB](https://www.themoviedb.org/).

## Build from source

The same stack, built from this repository instead of pulled:

```sh
git clone https://github.com/ifedan-ed/movienight.git
cd movienight
cp .env.example .env && chmod 600 .env
# Fill in .env. The self-hosting guide lists what to set.
docker network create movienight-ai     # once; for an optional AI container
docker compose up -d --build
docker compose exec api admin user add alice --name "Alice"
```

Coming from the Python version? Read [Upgrading from the Python version](https://ifedan-ed.github.io/movienight/operations/#upgrading-from-the-python-version) first. There is one new setting and one new container, and everyone signs in once more.

## How it fits together

<p align="center"><img src="docs/images/architecture.svg" width="100%" alt="Your people's devices reach Movie Night through your reverse proxy; Movie Night's api, worker and media service use Postgres, Meilisearch and Valkey, your own folders and TMDB, and optionally Jellyfin, Radarr, Sonarr, MDBList, an AI endpoint and SMTP."></p>

Requests go from Movie Night to Radarr or Sonarr, which hand the release to your download client; Movie Night reads their queue and lists back to show Downloading and Available ([Requests](https://ifedan-ed.github.io/movienight/requests/)):

<p align="center"><img src="docs/images/request-flow.svg" width="100%" alt="1: Movie Night adds the title to Radarr or Sonarr and asks for a search; 2: they send the release to qBittorrent or SABnzbd; 3: it finishes; 4: they import it into your folders. Movie Night reads back the queue, their lists and their history, and scans its library after an import."></p>

The server is written in Go. One image holds five commands:

- `api` serves the website, the JSON API and the add-on downloads.
- `worker` runs the scheduled jobs (library scans, Jellyfin syncs, IMDb ratings, the search catalog, digest emails) and the work the API queues.
- `media` scans your folders and plays the files with ffmpeg.
- `migrate` brings the database up to date before the others start.
- `admin` manages accounts.

Postgres holds everyone's data and the sign-in sessions. Meilisearch holds the search indexes. Valkey holds the shared caches and queues.

| Folder | What's in it |
|---|---|
| `server/` | The server: commands in `cmd/`, packages in `internal/`, SQL and migrations in `db/`. See [server/README.md](server/README.md) |
| `web/` | The website: plain JavaScript, no build step |
| `ios/` | The iPhone and iPad app and the Apple TV app (Swift, SwiftUI). See [ios/README.md](ios/README.md) |
| `mobile/` | The Android phone app (Expo, React Native). See [mobile/README.md](mobile/README.md) |
| `tv-android/` | The Android TV app (Kotlin, Compose for TV, Media3). See [tv-android/README.md](tv-android/README.md) |
| `kodi/` | The Kodi add-on |
| `jellyfin-plugin/` | The Jellyfin plugin (C#), built into the server image and served from `/jellyfin/` |
| `docs/` | [Configuration](docs/configuration.md), [limits and schedules](docs/limits.md), the API description (`openapi.json`) and the documentation site |
| `e2e/` | Browser flows (Playwright) against the real server |

## Development

Every tool runs in Docker. Nothing else needs installing on the host.

```sh
server/scripts/go.sh build ./...
server/scripts/test.sh     # starts a throwaway Postgres and Valkey and runs every Go test
```

The tests are behaviour tests over real HTTP against a real database. TMDB, Jellyfin, Radarr, Sonarr, Meilisearch, MDBList and the AI are fakes. The website is plain JavaScript in `web/static/`: edit and reload. For the Android app, run `cd mobile && npm install && npx expo start`. The iPhone and Apple TV apps are built from `ios/` (XcodeGen, then Xcode) and the TV app from `tv-android/` (Gradle).

After an API change, regenerate the API description that the Android app's types come from:

```sh
docker build -f server/Dockerfile -t movienight-server .
docker run --rm --entrypoint /usr/local/bin/api movienight-server -openapi > docs/openapi.json
cd mobile && npm run types
```

## API

The website and the apps use `/api/v1` and nothing else. The description is at `/api/v1/openapi.json` and interactive docs are at `/api/v1/docs`. Both need a signed-in person.

Every write must carry the header `X-Requested-With: movienight`. The scrobble endpoints are the exception, because players call them with a token.

## License

[AGPL-3.0](LICENSE). Title data and images come from TMDB. This product uses the TMDB API but is not endorsed or certified by TMDB.
