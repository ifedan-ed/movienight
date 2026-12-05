# Self-hosting

This guide takes you from an empty server to Movie Night running at your own address, with accounts for your people. Plan on about 20 minutes, most of it spent on your reverse proxy and your settings.

## Quick start

```sh
mkdir movienight && cd movienight
curl -fsSLO https://raw.githubusercontent.com/ifedan-ed/movienight/main/compose/docker-compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/ifedan-ed/movienight/main/compose/.env.example
chmod 600 .env && nano .env    # step 1
docker compose up -d           # step 2
docker compose exec api admin user add yourname --name "Your Name"
```

Then put your reverse proxy in front (step 3), open your address, sign in and add your libraries (step 5). The steps below explain each part.

## What you need

- A Linux server with Docker and the Compose plugin (`docker compose version`). Without them, Docker's script installs both on Debian (testing too) and Ubuntu: `curl -fsSL https://get.docker.com | sh` ([Docker's install guide](https://docs.docker.com/engine/install/) has the other ways). 2 CPUs and 2 GB of RAM are plenty for a household; Meilisearch likes a little more for a big library. Converting a film the browser can't play takes about one CPU core per film playing at 1080p; most films play without it.
- A domain name pointing at the server, and a reverse proxy for TLS (Caddy, nginx, Traefik...). To try it first without one, see the end of step 3.
- An IPv4 connection to the internet, or the two settings in [IPv6-only servers](#ipv6-only-servers).
- Your films and shows in a folder on the server, or on another machine (step 5). Jellyfin is optional: Movie Night plays the files itself.
- A free TMDB API key: <https://www.themoviedb.org/settings/api>.
- About 30 GB of disk for TMDB's posters and backdrops, which Movie Night keeps and serves itself, filling them in over the first couple of days (at most `IMAGE_STORE_MAX_GB`, 50 GB by default).
- Optional: Radarr and Sonarr (requests), MDBList (lists and outside scores), an OpenAI-compatible AI endpoint (AI rows and search guesses) and SMTP (digest emails).

## IPv6-only servers

A server with only IPv6 needs two things set up before the first `docker compose up -d`. If TMDB can't be reached at that first start, the search catalog, which is first built then, is tried again by itself (after 1, 5, 15 and 60 minutes, then hourly) until it can, and admins see the failure at the top of Profile until then.

The image registry, `ghcr.io`, has no IPv6 address, so the pull fails with `network is unreachable`, and so does `docker compose pull` on every upgrade. Docker Hub (Postgres, Meilisearch, Valkey), `raw.githubusercontent.com`, TMDB and IMDb all answer over IPv6. Any of these gets the image:

- your provider's NAT64 and DNS64, if it has them;
- a public NAT64 service: in `/etc/hosts`, map `ghcr.io` to the NAT64 form of its IPv4 address (the service's prefix followed by that address);
- pull on a machine with IPv4 and copy the image over: `docker save ghcr.io/ifedan-ed/movienight:latest | ssh yourserver docker load`.

Docker's own networks have only IPv4 unless asked, so the containers can't reach TMDB: the site starts and looks healthy, but titles never match and no posters come. Next to `docker-compose.yml`, write a `docker-compose.override.yml` (Compose reads it by itself):

```yaml
networks:
  default:
    enable_ipv6: true
    ipam:
      config:
        - subnet: ${MOVIENIGHT_SUBNET}
        - subnet: fd00:137::/64
```

Docker 27 and later send this network's IPv6 traffic out through the host on their own. A network's settings change only when it is made again: if the stack has started already, run `docker compose down`, then `docker compose up -d`.

## 1. Get the compose file and settings

Movie Night comes as one ready-made image, `ghcr.io/ifedan-ed/movienight`, for amd64 and arm64. In an empty folder:

```sh
curl -fsSLO https://raw.githubusercontent.com/ifedan-ed/movienight/main/compose/docker-compose.yml
curl -fsSL -o .env https://raw.githubusercontent.com/ifedan-ed/movienight/main/compose/.env.example
chmod 600 .env
```

Open `.env` and fill in the first part:

| Setting | What to put |
|---|---|
| `MOVIENIGHT_VERSION` | `latest`, or a release such as `1.2.3` to stay on it. |
| `PUBLIC_URL` | Your address, e.g. `https://movies.example.com`. |
| `OWNER_USERNAME` | Your own username (you'll make it below). The owner is always an admin. |
| `TIMEZONE` | Your time zone, e.g. `Europe/London`: the clock the background jobs run on. Each person's own dates follow the zone their browser or phone reports, or one they pick in Profile. |
| `TMDB_API_KEY` | Your TMDB key. |
| `SECRET_KEY`, `POSTGRES_PASSWORD`, `VALKEY_PASSWORD`, `MEILI_MASTER_KEY`, `MEDIA_SECRET` | A different random string for each: `openssl rand -hex 32`. Keep them. `SECRET_KEY` encrypts each person's Jellyfin token. |
| `PASSWORD_SIGNIN` | `true` (already set) to sign in with a username and password. See [Sign-in](sign-in.md) for OIDC. |
| `MOVIENIGHT_SUBNET`, `TRUSTED_PROXY` | Leave them as they are unless step 3 says otherwise. |
| `MEDIA_FOLDER` | The folder that holds your films and shows, e.g. `/srv/media` (or the media service on another machine: step 5). |

Every other setting is in the [configuration reference](configuration.md); add the lines you need to `.env`. A required setting left empty stops the server with a message naming it, so a mistake shows at once in `docker compose logs api`.

## 2. Start it

```sh
docker compose up -d
docker compose ps                         # migrate exited 0, api healthy, worker and media running
curl -s http://127.0.0.1:8137/healthz     # {"status":"ok"}
```

The stack is:

| Container | What it does |
|---|---|
| `migrate` | Runs once on every start, before the others: brings the database schema up to date, then exits. |
| `api` | Serves the website, the API, sign-in and the add-on downloads on `127.0.0.1:8137`. |
| `worker` | Runs the background jobs (library scans, Jellyfin syncs, IMDb ratings, the search catalog, digest emails) and the work the API hands it. |
| `media` | Scans your folders and plays the files with ffmpeg. Only `api` talks to it. |
| `postgres` | Everyone's data, and the sign-in sessions. |
| `meilisearch` | The search indexes. |
| `valkey` | Shared caches, the sign-in lockout and the worker's queues, behind `VALKEY_PASSWORD`. Nothing in it needs keeping. |

## 3. Put it behind your reverse proxy

Movie Night listens on `127.0.0.1:8137` only. With Caddy:

```caddy
movies.example.com {
    reverse_proxy 127.0.0.1:8137
}
```

With nginx, proxy `/` to `http://127.0.0.1:8137` and pass `Host`, `X-Forwarded-For` and `X-Forwarded-Proto`.

Movie Night counts wrong passwords and TV sign-in codes per visitor address, and believes the `X-Forwarded-For` header only from the address in `TRUSTED_PROXY`. A proxy on the host reaching `127.0.0.1:8137` arrives from the gateway of the Compose network, the first address of `MOVIENIGHT_SUBNET`, which is what `.env.example` puts in `TRUSTED_PROXY`. Check it with:

```sh
docker network inspect movienight_default --format '{{(index .IPAM.Config 0).Gateway}}'
```

If `docker compose up` said the range overlaps another network, pick a free one and change both lines. For a proxy running as a container on that network, put its own address in `TRUSTED_PROXY`; with nothing in front, `none`. Run `docker compose up -d` after a change.

To try Movie Night before you have a domain, skip the proxy: set `PUBLIC_URL=http://localhost:8137`, run `docker compose up -d`, and from your own computer open a tunnel with `ssh -L 8137:127.0.0.1:8137 you@yourserver`. Then open <http://localhost:8137> there. Set your real address in `PUBLIC_URL` once the proxy is in place.

## 4. Make your accounts

```sh
docker compose exec api admin user add yourname --name "Your Name"
docker compose exec api admin user add alice --name "Alice" --email alice@example.com
```

Each command asks for the password twice. Open your address and sign in. People can change their own password under Profile → Account. More in [Sign-in](sign-in.md).

## 5. Media libraries

`MEDIA_FOLDER` is mounted read-only into the `media` container as `/media`. The media service runs as uid 1000, so the folders and files must be readable by that user (readable by everyone is enough). Sign in as the owner, open Profile → Libraries and add a library: a name, films or shows, and its folders as the container sees them, such as `/media/Films`. A library can have several folders. The scan starts at once, runs again every 30 minutes and within a minute or so of Radarr or Sonarr importing a file, and Scan now runs it whenever you like. Only new and changed files are read again; a file that is gone leaves the library.

Name files the way Radarr, Sonarr, Plex or Jellyfin do and they match on their own:

```
/media/Films/Inception (2010)/Inception (2010).mkv
/media/Films/Heat (1995) [tmdbid-949]/Heat (1995) - 1080p.mkv
/media/Shows/Breaking Bad (2008)/Season 01/Breaking Bad - S01E01 - Pilot.mkv
```

A TMDB, IMDb or TVDB id in a folder or file name (`[tmdbid-949]`, `{imdb-tt0113277}`, `[tvdbid-81189]`) settles the match. Subtitle files beside a video are found by name, with the language in it: `Inception (2010).en.srt`, `Inception (2010).fr.forced.ass`. Trailers, samples and extras folders are left out. A file that can't be read, or whose name matches nothing, is listed under its library; Match puts it right with its TMDB id, and the fix stays over later scans.

Every film or episode plays in the browser with Play here, in the cheapest way the browser allows: the file as it is, the picture copied into HLS when only the container doesn't suit (an MKV, cheap), or converted to H.264 when the browser can't decode the picture (HEVC in Chrome, for example). `MEDIA_MAX_TRANSCODES` caps how many films convert at once (2).

A copy or a conversion starts at once: the media service starts ffmpeg as soon as Play is pressed, while the player is still loading, and cuts the film into two-second segments, so the player waits only for the first two seconds to be made. A seek starts the same way from the segment it lands in. On a CPU without a GPU, a 1080p conversion usually starts in one to three seconds, a little more with a picture subtitle drawn in; a copy in about one.

The player's Quality choice (1080p at 8 Mbps, 720p at 4 Mbps, 480p at 1.5 Mbps) converts the film to that size and bitrate as it plays, to save data on a phone. Each such play is a conversion and counts towards `MEDIA_MAX_TRANSCODES`. When none is free, a change of quality is refused with a message and the film plays on as it was; a play started with a lower quality kept on that device plays at the file's own quality and says so.

### The media service on another machine

The media service can run on the machine that holds the files, with the rest of Movie Night elsewhere. Only Movie Night's api and worker call it, so it needs no database and no other settings; browsers get the video through Movie Night, or straight from that machine (below).

On the machine with the files, copy `docker-compose.media-host.yml` from the repository and get the same image under the name it uses:

```sh
docker pull ghcr.io/ifedan-ed/movienight:latest
docker tag ghcr.io/ifedan-ed/movienight:latest movienight-server:latest
```

Use the same version as the Movie Night machine. Next to the compose file, write a `.env` with three lines:

```sh
MEDIA_SECRET=...           # the same as on the Movie Night machine
MEDIA_FOLDER=/srv/media    # the folder with the films and shows
MEDIA_BIND=100.64.0.7      # this machine's private address, such as its Tailscale one
```

Then start it with `docker compose -f docker-compose.media-host.yml up -d`. It listens on port 8100 of that address only.

On the Movie Night machine, in `.env`:

- empty `COMPOSE_PROFILES`, so no local media service starts (with a build from source: remove `:docker-compose.media.yml` from `COMPOSE_FILE`);
- set `MEDIA_URL=http://100.64.0.7:8100` and the same `MEDIA_SECRET`;
- run `docker compose up -d`.

Keep port 8100 on a private network or a VPN such as Tailscale: the secret guards every call, but the traffic is plain HTTP. Library folders are written as the media machine's container sees them, under `/media`.

#### Video straight from the media machine

As set up above, every film travels from the media machine to Movie Night and on to the browser. With a public address for the media machine, the browser fetches the video from it directly, and Movie Night's own connection carries only the website. Movie Night still decides who may play what: each play's link is signed and lasts six hours, and the media service checks it before it sends a byte. Plays from Jellyfin are unchanged.

On the media machine:

- add `MEDIA_ALLOWED_ORIGIN=https://movies.example.com` (Movie Night's `PUBLIC_URL`) to the `.env` next to `docker-compose.media-host.yml`, and run `docker compose -f docker-compose.media-host.yml up -d` again;
- put a reverse proxy with TLS in front of it, on a public name such as `media.example.com`, that passes on `/stream/` and nothing else. Everything outside `/stream/` is the api's side of the media service. With Caddy:

```
media.example.com {
	handle /stream/* {
		reverse_proxy 100.64.0.7:8100
	}
	handle {
		respond 404
	}
}
```

On the Movie Night machine, set `MEDIA_PUBLIC_URL=https://media.example.com` in `.env` and run `docker compose up -d`. `MEDIA_URL` stays the private address: scans and the api's other calls keep going over it. To go back, empty `MEDIA_PUBLIC_URL`; plays already running finish where they started.

### Hardware encoding

Without a GPU, conversions run on the CPU with x264's `veryfast` preset and whole-pixel motion search (`subme=0`, as Jellyfin uses: about a quarter faster for a few percent more data), and 4K is converted to 1080p. With a GPU, pass its device into the `media` container and say which encoder to use:

| GPU | Setting | Device |
|---|---|---|
| Intel or AMD | `MEDIA_HWACCEL=vaapi` | `devices: ["/dev/dri:/dev/dri"]` |
| Intel Quick Sync | `MEDIA_HWACCEL=qsv` | `devices: ["/dev/dri:/dev/dri"]` |
| NVIDIA | `MEDIA_HWACCEL=nvenc` | the NVIDIA Container Toolkit, `gpus: all` |

The container's user must be allowed to use the device: add `group_add` with the group that owns `/dev/dri/renderD128` (often `render`). The media service tries one frame at start and stops with a message if the encoder doesn't work. Another render node goes in `MEDIA_HWACCEL_DEVICE`.

## 6. Jellyfin (optional)

Set `JELLYFIN_BASE_URL`, `JELLYFIN_PUBLIC_URL`, `JELLYFIN_API_KEY` and `JELLYFIN_USER_ID` (a user who sees every library) to add Jellyfin as a second source. Its library syncs as soon as the worker starts, then every 30 minutes, and after Radarr or Sonarr imports a file. Each person links their own Jellyfin account in Profile → Jellyfin, and from then on their plays come into their history. A title in both plays from the media library. See [Jellyfin and players](jellyfin.md) for instant plays and the plugin.

## 7. Everything else (optional)

| Feature | Settings |
|---|---|
| Requests | `RADARR_URL`, `RADARR_API_KEY`, `RADARR_ROOT_FOLDER`, `RADARR_QUALITY_PROFILE` and the same four for Sonarr (see [Requests](requests.md)) |
| Lists and outside scores | `MDBLIST_API_KEY` |
| Subtitles online, beyond Podnapisi and Addic7ed | `OPENSUBTITLES_API_KEY` (with `OPENSUBTITLES_USERNAME` and `OPENSUBTITLES_PASSWORD` for downloads), `SUBDL_API_KEY`, `SUBSOURCE_API_KEY`, `JIMAKU_API_KEY` |
| AI rows, digest wording, plot search guesses | `LITELLM_BASE_URL`, `LITELLM_API_KEY`, `LITELLM_MODEL`, `SEARCH_AI_MODEL` (any OpenAI-compatible endpoint) |
| Weekly digest and month-in-review emails | `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` |
| Password autofill in your own iPhone app build | `APPLE_APP_ID` (see [Apps and Kodi](devices.md#iphone-and-ipad)) |
| Notifications in your own iPhone app build | `APNS_KEY_BASE64`, `APNS_KEY_ID`, `APNS_TEAM_ID`, `APNS_TOPIC` (see [configuration](configuration.md#notifications)) |
| Crash and error reports to GlitchTip or Sentry | `ERROR_REPORTS_SERVER_DSN`, `ERROR_REPORTS_WEB_DSN`, `ERROR_REPORTS_APP_DSN` (see below) |

After changing `.env`, run `docker compose up -d` to apply it.

### Error reports

Make three projects in GlitchTip or Sentry, one each for the server, the
website and the apps, and put their DSNs in the three settings. Leave
out any you don't want. The website and the app send their reports to
your Movie Night, which checks them, limits how many come in and forwards
them. They never see a DSN, so nobody can read one from the code and fill
your collector.

A report has the error message, its stack trace, the browser or OS, the
app version and the page's path without its query string. It has no
names, emails, tokens or request bodies, and the collector never sees a
visitor's IP address. `ERROR_REPORTS_ENVIRONMENT` changes the environment
reports are filed under (`production` by default).

## Build from source

Instead of the ready-made image, the repository's own `docker-compose.yml` builds it:

```sh
git clone https://github.com/ifedan-ed/movienight.git
cd movienight
cp .env.example .env && chmod 600 .env    # the same settings, plus MEILI_API_KEY = MEILI_MASTER_KEY
docker network create movienight-ai       # once; it joins this network for an optional AI container
docker compose up -d --build
```

The first build takes a few minutes (it also builds the Jellyfin plugin). Its network has no fixed range, so `TRUSTED_PROXY` is the gateway that the `docker network inspect` command in step 3 prints; until it is set, `api` and `worker` stop at start with a message naming it.

## Next steps

- [Apps and Kodi](devices.md)
- [Backups and upgrades](operations.md)
- [Limits and schedules](limits.md): what Movie Night does by itself, and when
