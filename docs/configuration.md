# Configuration

Every install-wide setting comes from the environment, which
`docker compose` fills from `.env` (`env_file` in the compose file).
`.env.example` is the template to copy; the server reads the settings in
`server/internal/config` (the media service's in `media.go` there). Each person's own settings (Jellyfin account,
players, Home rows, emails, time zone) are in the database and changed in
the app, not here.

After changing `.env`: `docker compose up -d` (the containers are recreated
with the new values).

A setting that names a place, a key or the owner has no default: a missing
one stops startup with a message naming it, and every problem is listed at
once. A half-configured service (`RADARR_URL` without `RADARR_API_KEY`,
`OIDC_ISSUER` without `OIDC_CLIENT_ID`, ...) is an error too, not "off". A
number or a true/false setting left empty takes its default; one that isn't
a number or a true/false (`true`/`false`, `1`/`0`, `yes`/`no`, `on`/`off`)
stops startup. Unknown names are ignored, so check the spelling of a
setting that seems to have no effect.

The Kodi add-on and the phone app ask for your address; nothing in them
needs to change for your server.

## Required

| Setting | Default | What it does |
|---|---|---|
| `SECRET_KEY` | required | Encrypts each person's Jellyfin token and keys the signatures of the sign-in forms. Generate once (`openssl rand -base64 48`) and keep it: a new key makes every stored Jellyfin link unreadable, so everyone has to connect Jellyfin again |
| `POSTGRES_PASSWORD` | required | Used by the compose file for the Postgres container and to build `DATABASE_URL` |
| `VALKEY_PASSWORD` | required | Valkey's password (`openssl rand -hex 32`; letters and digits only, as it goes into a URL). The compose file gives it to the Valkey container and builds `VALKEY_URL` from it. A new one takes effect when Valkey, api and worker are recreated |
| `TMDB_API_KEY` | required | Titles, discovery, search, people. (TMDB's pictures need no key: see [Pictures](#pictures)) |
| `MEDIA_FOLDER` | required by `docker-compose.media.yml` | The folder on the host that holds your films and shows. The `media` service sees it read-only as `/media`, so a library's folders are written as `/media/...` in the website. Not needed when the media service runs on another machine |
| `COMPOSE_FILE` | `docker-compose.yml:docker-compose.media.yml` in `.env.example` | Read by Docker Compose: the files to start. With the media service on another machine, leave out `docker-compose.media.yml` ([self-hosting](self-hosting.md#the-media-service-on-another-machine)) |
| `MEDIA_SECRET` | required with `MEDIA_URL` | Shared by the api and the media service; every call between them carries it. At least 16 characters (`openssl rand -base64 32`) |
| `PUBLIC_URL` | required | Movie Night's own address, e.g. `https://movies.example.com`: links in emails, a player's link back (`{done}`), the Jellyfin plugin catalog, the OIDC callback. An `https` address also marks the cookies Secure |
| `OWNER_USERNAME` | required | The sign-in username of the install's owner, who is always an admin |
| `TIMEZONE` | required | An IANA zone name (e.g. `Europe/London`): the install's clock. The worker's schedule runs on it (Monday 09:00, 02:30, ...). Each person's own dates follow their own zone, the one their browser or phone reports or one they picked in Profile → Time zone (history's days, "this year" in Profile, Home's morning/noon/night rows and daily shuffle, "today" for aired episodes, a watch date given without a time at 20:00 that day, their digest weeks, months and years, due at 09:00 on their own Monday); `TIMEZONE` is the zone of someone who has neither reported nor picked one (a new account before its first page load, someone who only uses Kodi). An unknown name stops startup |
| `TRUSTED_PROXY` | required | Your reverse proxy's address(es) as the app sees them: IPs or CIDRs, comma separated, or `none` when nothing sits in front. Only a request from one of these has its `X-Forwarded-For` believed, which is what the per-network ceiling on password checks and the TV pairing limit count by. With a proxy on the host in front of `127.0.0.1:8137`, it is the gateway of the compose network: `docker network inspect movienight_default --format '{{(index .IPAM.Config 0).Gateway}}'`. With a proxy container on that network, its address. Trusting the wrong address makes every visitor look like the proxy, so everyone would share one network's ceiling (wrong passwords are counted per account, not per address, so nobody is locked out by it, but a flood from one place would slow everyone) |
| `MEILI_MASTER_KEY` | (empty), set one | Given to the Meilisearch container by the compose file. Set a long random one (`openssl rand -base64 32`): without it Meilisearch answers anything on the compose network |
| `MEILI_API_KEY` | (empty) | What Movie Night sends to Meilisearch. Movie Night creates and configures its indexes, so it needs the master key (or an admin key): the simplest is the same value as `MEILI_MASTER_KEY` |

## Media libraries

Movie Night plays your films and shows itself. The `media` command scans
the folders and plays the files with ffmpeg; it runs next to the files.
The api reaches it at `MEDIA_URL`. A browser gets a library file's bytes
through the api's stream proxy, or, with `MEDIA_PUBLIC_URL` set, straight
from the media service's public address; either way the api decides who
may play what and signs every play's link. An admin sets up the libraries
in Profile → Libraries.

| Setting | Read by | Default | What it does |
|---|---|---|---|
| `MEDIA_URL` | api, worker | `http://media:8100`, set by `docker-compose.media.yml` | Where the api reaches the media service; set it yourself for one on another machine. Empty, with `MEDIA_SECRET` empty too: no libraries (Jellyfin may still be the source). One without the other stops startup |
| `MEDIA_SECRET` | api, worker, media | required | See [Required](#required) |
| `MEDIA_PUBLIC_URL` | api | (empty) | The media service's public address, an origin only (`https://media.example.com`). Set: library plays get their file, HLS, subtitle and font addresses there, so the video comes straight from the machine with the files, and the site's Content-Security-Policy allows that origin. Their links are signed with a key derived from `MEDIA_SECRET`, which the media service checks itself. Empty: library files pass through the api, as Jellyfin plays always do. Needs `MEDIA_URL`, and https when `PUBLIC_URL` is. The media service needs `MEDIA_ALLOWED_ORIGIN` ([self-hosting](self-hosting.md#video-straight-from-the-media-machine)) |
| `MEDIA_ALLOWED_ORIGIN` | media | (empty) | The site's origin (`PUBLIC_URL`, such as `https://movies.example.com`) when the api has `MEDIA_PUBLIC_URL`. Set: the media service also serves `/stream/<link>/...`, the one public part of it, checked by the signed link alone, and lets only that origin's pages read the answers (CORS). Empty: there is no public route |
| `MEDIA_LIBRARIES` | media | `/media` in the media compose files | The folders the media service may read, comma separated full paths. A library's folders must be inside one; nothing outside is ever opened |
| `MEDIA_CACHE_DIR` | media | `/cache` in the media compose files (the `movienight-media-cache` volume); else `movienight-media` in the system's temporary folder | Transcoded segments while a film plays (removed when it stops), the subtitles and fonts taken out of files (removed after 3 days unused), and each played file's keyframe list (a few kilobytes, removed after 180 days unused). ffmpeg runs up to ten minutes ahead of each player, so leave room for a few films' segments plus ten minutes of each |
| `MEDIA_MAX_TRANSCODES` | media | `2` | How many films are converted at once (the picture encoded again). One more play that needs it is told to try again in a moment. Files the browser plays as they are, or with only the container changed, are not counted. A lower quality picked in the player (Quality) is always a conversion |
| `MEDIA_PROBE_WORKERS` | media | `4` | How many files ffprobe reads at once while scanning |
| `MEDIA_HWACCEL` | media | `none` | Hardware encoding for transcodes: `none`, `vaapi` (Intel and AMD), `qsv` (Intel Quick Sync) or `nvenc` (NVIDIA). The media service tries one frame at start and stops with a message if the encoder doesn't work. With `none` it logs when it sees a GPU it could use |
| `MEDIA_HWACCEL_DEVICE` | media | `/dev/dri/renderD128` | The GPU's render node for `vaapi` and `qsv` |
| `MEDIA_BIND` | `docker-compose.media-host.yml` | required there | The address the media service listens on when it runs alone on another machine: a private one, such as its Tailscale address |

## Jellyfin

Optional: all four or none. With Jellyfin set up, its library is a second
source next to the media libraries; a title in both plays from the library.

| Setting | Default | What it does |
|---|---|---|
| `JELLYFIN_BASE_URL` | (empty) | Where the server reaches Jellyfin (can be an internal address) |
| `JELLYFIN_PUBLIC_URL` | (empty) | The Jellyfin address people's browsers use (links to Jellyfin, and the address shown in Profile → Jellyfin) |
| `JELLYFIN_API_KEY` | (empty) | Jellyfin Dashboard, API Keys. Reads the library for everyone |
| `JELLYFIN_USER_ID` | (empty) | A Jellyfin user who sees every library. The whole library is read as this user; if that read fails, comes back incomplete or lists nothing (a 404, an empty answer, or the user no longer sees the libraries), nothing is removed and admins see why at the top of Profile ([limits](limits.md#watches-finished-it-and-progress)) |

## Sign-in and people

| Setting | Default | What it does |
|---|---|---|
| `OIDC_ISSUER` | (empty) | The provider's issuer URL (e.g. `https://sso.example.com/application/o/movienight/`). With `OIDC_CLIENT_ID`, Movie Night does the login itself: it redirects to the provider, reads the ID token and keeps its own session ([Sign-in](sign-in.md)). One without the other stops startup |
| `OIDC_CLIENT_ID` | (empty) | The client id the provider issued for Movie Night |
| `OIDC_CLIENT_SECRET` | (empty) | The client secret (leave empty for a public client using PKCE) |
| `OIDC_SCOPES` | `openid email profile` | Scopes to request |
| `OIDC_REDIRECT_URL` | (empty) | Overrides the callback URL; default `{PUBLIC_URL}/api/v1/auth/oidc/callback`, which must be registered on the provider |
| `OIDC_BUTTON_LABEL` | `Sign in` | Label for the sign-in button |
| `OIDC_USERNAME_CLAIM` | (empty) | Claim used as the Movie Night username; empty: `preferred_username`, then the email's local part, then the subject |
| `PASSWORD_SIGNIN` | `false` | Sign-in with a username and password: the website's `/signin` form (with the OIDC button too when OIDC is set up) and the phone app's fields (`POST /api/v1/auth/password`; the app reads `GET /api/v1/auth/methods` and shows only the browser sign-in while this is off). Accounts are made and passwords set with `admin user add NAME` and `admin user password NAME`; no sign-up page ([Sign-in](sign-in.md)) |
| `PASSWORD_MIN_LENGTH` | `10` | Shortest password accepted when one is set or changed |
| `OIDC_SESSION_DAYS` | `30` | How long a browser stays signed in (password and OIDC sign-ins alike). Sessions are kept on the server, so signing out ends one at once |
| `AUTH_DEV_ALLOWED` | `false` | Local development and tests only: a caller signs in as the user in `X-Dev-User` (or `AUTH_DEV_USER` without the header). Never on a server others can reach |
| `AUTH_DEV_USER` | (empty) | Local development and tests only: act as this username with no session. Never on a server others can reach |
| `ADMIN_USERS` | (empty) | More admins, comma separated. Admins can rescan the library, sync every MDBList list and remove catalog lists |
| `USER_ALIASES` | (empty) | `other=main,other2=main2`: one person with two sign-in accounts shares one Movie Night |
| `APP_DEV_REDIRECTS` | `false` | `true` also accepts Expo Go's `exp://` sign-in address (development only) |
| `APPLE_APP_ID` | (empty) | Your iPhone app build's Apple app id, `TEAMID.bundle.id` (e.g. `ABCDE12345.com.example.movienight`): served at `/.well-known/apple-app-site-association` so iOS offers the site's saved passwords on the app's sign-in fields. Needs the app built with `webcredentials:<your host>` in `ios.associatedDomains`. Empty: that address is a 404 and the app signs in without autofill |
| `DEVICE_IDLE_DAYS` | `90` | A phone's or TV's sign-in runs out after this many days unused (a security measure: the sign-in provider never sees device tokens). Each device's date shows in Profile → Signed-in devices ([limits](limits.md#technical-limits-not-usage-caps)) |
| `DEVICE_MAX_DAYS` | `365` | ... and this many days after it signed in, however much it is used |
| `SIGNIN_CHECKS_PER_MINUTE` | `60` | Password checks (the website's `/signin` and the app's password sign-in together) one network may make in a minute (an IPv4 address, or an IPv6 /64); then 429 "Too many sign-ins from here right now". A flood ceiling only: wrong passwords are counted per account, with growing waits and a gentler count on the account's own devices ([Limits](limits.md), Sign-in) |
| `PAIR_STARTS_PER_ADDRESS` | `10` | New TV codes (Kodi's and the TV app's together) one address may ask for in 10 minutes (an IPv6 /64 counts as one); then 429 "Too many sign-ins from here". A flood guard on the one sign-in the proxy lets through |
| `PAIR_CODES_WAITING` | `200` | TV codes waiting at once for the whole install; then 429 "Too many sign-ins are waiting" |
| `TEXT_MAX_CHARS` | `5000` | How long a comment (review), a list description, a player's link or the Jellyfin password typed to connect may be; longer is refused in plain words, and the phone's comment box counts down to it |
| `SEARCH_MAX_CHARS` | `200` | How long a search (or a plot described for the AI's best guess) may be |
| `NAME_MAX_CHARS` | `300` | How long a name a person types may be: a list's name, an MDBList list id or link, the list explorer's search, a player's name, a Jellyfin username, a Discover sort |
| `REPORTED_MAX_CHARS` | `500` | How long what a player, the Kodi add-on or the Jellyfin plugin reports may be: a title, a series or episode name, the app and device names, the sender's reference, a provider id |
| `BATCH_MAX_ITEMS` | `1000` | How many items one call may carry: watches to remove, episodes to mark, Home rows, seasons in a request, posters to fill. The website and the phone split bigger calls to fit (they read it from `/api/v1/me`) |

## Optional services

| Setting | Default | What it does |
|---|---|---|
| `RADARR_URL`, `RADARR_API_KEY`, `RADARR_ROOT_FOLDER`, `RADARR_QUALITY_PROFILE` | (empty) | Requests for films. All four or none. The root folder is the path as Radarr lists it; the quality profile is its id (`admin arr check` lists both). Empty: films have no Request button ([Requests](requests.md)) |
| `SONARR_URL`, `SONARR_API_KEY`, `SONARR_ROOT_FOLDER`, `SONARR_QUALITY_PROFILE` | (empty) | The same for shows. Sonarr 4 or later |
| `DRY_RUN` | `false` | `true` changes nothing outside the install: requests are kept but not sent to Radarr or Sonarr, no Jellyfin played marks or sign-outs, and no email (a send succeeds without sending). For a test install or a copy of a live database; reads still go out |
| `MDBLIST_API_KEY` | (empty) | MDBList: list explorer, followed lists, outside scores, search fallback. Movie Night puts no allowance of its own on these; when MDBList refuses (its own limit for the key) the kept scores and lists go on showing ([limits](limits.md#mdblist-and-outside-scores)) |
| `SCORES_FILL_SHARE` | `70` | The percentage of MDBList's daily allowance the worker may spend filling in outside scores ahead of time, so title pages find them kept; the rest is left for title pages, the lists sync and the search fallback. A whole number from 0 to 100; 0 turns the fill off. Needs `MDBLIST_API_KEY` ([limits](limits.md#mdblist-and-outside-scores)) |
| `IMDB_RATINGS_ENABLED` | `true` | Loads IMDb's free ratings file every night |
| `LITELLM_BASE_URL` | (empty) | Any OpenAI-compatible endpoint, e.g. `http://litellm:4000/v1`. Required when `LITELLM_API_KEY` is set |
| `LITELLM_API_KEY` | (empty) | The endpoint's key. Also needed by the AI search |
| `LITELLM_MODEL` | (empty) | The model for "Picked for you" rows and the digest wording. Both this and the key must be set. These calls have no daily allowance ([limits](limits.md#recommendations-and-the-ai-rows)) |
| `LITELLM_MAX_TOKENS` | `8000` | Output tokens a reply may use (reasoning models need room) |
| `AI_ROWS_CACHE_TTL_HOURS` | `24` | "Picked for you" rows are rebuilt once this old |
| `AI_REFRESH_AFTER_WATCHES` | `3` | ... or after this many new watches |
| `AI_PROMPT_TITLES` | `60` | "Picked for you" reads a person's this many latest films and best film ratings (to fit the model's context window; the first row says what was read) |
| `AI_PROMPT_COMMENTS` | `20` | ... and this many of their latest comments |
| `AI_PROMPT_COMMENT_CHARS` | `300` | ... the first this many characters of each (a longer one ends with "…", and the row says how many were shortened) |
| `SEARCH_AI_MODEL` | (empty) | The model for the AI's best guess in search. Empty: off. No cap on how often it is asked ([limits](limits.md#search-and-the-ais-best-guess)) |
| `SEARCH_AI_MAX_TOKENS` | `1500` | Output tokens the search AI's answer may use (a reasoning model thinks within them). When it runs out before answering, "Best guess" says so and the log says to raise this |
| `MAIL_SENDER` | `smtp` | How the digests go out: `smtp` (the `SMTP_*` settings) or `smtp2go` (SMTP2GO's HTTP API). Anything else stops startup |
| `SMTP2GO_API_KEY_FILE` | (empty) | With `MAIL_SENDER=smtp2go` (then required): a file holding the SMTP2GO API key, read at start-up; one that is missing, empty or unreadable stops startup. The containers run as uid 1000 and see the `movienight-data` volume read-only at `/data`, so a key file there must be readable by uid 1000 |
| `SMTP_HOST` | (empty) | With `MAIL_SENDER=smtp`: the mail server for the digests. Empty: no emails at all |
| `SMTP_PORT` | `587` | `465` uses SSL from the start; anything else plain SMTP, upgraded with STARTTLS |
| `SMTP_STARTTLS` | `true` | STARTTLS on ports other than 465 |
| `SMTP_USER`, `SMTP_PASSWORD` | (empty) | Mail server login, if it needs one |
| `SMTP_FROM` | `Movie Night <movienight@example.com>` | The sender, for either `MAIL_SENDER` |
| `DIGEST_SEND_TRIES` | `3` | How many times the schedule (and its hourly catch-up) tries one person's digest of one period when the mail server clearly fails (no connection, a refusal with an error code); then it is given up on for that period, with an ERROR in the log ("Send it to me now" still works). A send whose fate is unknown (the connection broke after the email was handed over, or the app stopped midway) counts as sent and is never repeated ([limits](limits.md#background-jobs)) |
| `JELLYFIN_WEBHOOK_SECRET` | (empty) | The shared secret for the Jellyfin Webhook plugin and the Movie Night plugin for Jellyfin (sent as `X-MovieNight-Token`). Empty: both are refused with 503 |

## Subtitles online

The player's subtitle menu starts with Download subtitles (shown when at
least one source is on). It asks every source that is
on at once and lists what they offer for the file playing. A picked
subtitle is stored as a track of that file for the whole household. These
sites hold subtitles their users uploaded, and each has its own terms.

Every setting here is optional. A source that needs a key is off without
it. Podnapisi and Gestdown need none and are on. `SUBTITLE_SOURCES`
replaces that rule with an exact list.

| Setting | Default | What it does |
|---|---|---|
| `SUBTITLE_SOURCES` | (empty) | The sources to use, comma separated: `opensubtitles`, `subdl`, `subsource`, `jimaku`, `podnapisi`, `gestdown`, or `none` for no Search online. Empty: every source whose key is set, plus Podnapisi and Gestdown. An unknown name, or a source listed without its key, stops startup |
| `OPENSUBTITLES_API_KEY` | (empty) | OpenSubtitles.com: a consumer key from your account's API page. Searches use it alone. The file's hash goes with each search, so the subtitle made for that very file comes first |
| `OPENSUBTITLES_USERNAME`, `OPENSUBTITLES_PASSWORD` | (empty) | An OpenSubtitles account. Downloads then count against its daily quota (20 on a free account). Without them the key allows only a few downloads a day from your server's address. Both or neither; either one without the key stops startup. A refused login is not tried again for 15 minutes |
| `SUBDL_API_KEY` | (empty) | SubDL (subdl.com) |
| `SUBSOURCE_API_KEY` | (empty) | SubSource (subsource.net) |
| `JIMAKU_API_KEY` | (empty) | Jimaku (jimaku.cc): anime, searched only when the language is Japanese |

Podnapisi searches by title and year. Gestdown passes on Addic7ed's
subtitles and has TV only.

Each person may search 30 times and download 20 subtitles an hour. A
search's answer is kept for an hour, so asking again costs the sites
nothing. When OpenSubtitles' daily downloads are used up, its results stay
listed but greyed out, and the player says when they come back. The other
limits are in [limits](limits.md#subtitles-online).

## Error reports

Crashes and errors can go to a Sentry-compatible collector such as
GlitchTip or Sentry. Each part is off while its setting is empty. Make one
project per part in the collector and copy each project's DSN.

The website and the phone app never get a DSN. They send their reports to
Movie Night (`POST /api/v1/errors/web` and `/api/v1/errors/app`), which
forwards them with the DSN set here. One address may send 20 reports in
10 minutes, and everyone together 300 an hour per part. Reports over that
are dropped.

A report holds the error message, its stack trace, the browser or OS and
the app version, and the page's path without its query string. It never
holds a name, a username, an email address, a token, a cookie or a request
body. The collector sees Movie Night's address, never the visitor's.

| Setting | Default | What it does |
|---|---|---|
| `ERROR_REPORTS_SERVER_DSN` | (empty) | The api's and the worker's own errors: everything they log at ERROR, panics included |
| `ERROR_REPORTS_WEB_DSN` | (empty) | The website's errors. While it is set, the website loads the reporter (`/static/vendor/sentry.min.js`) |
| `ERROR_REPORTS_APP_DSN` | (empty) | The apps' errors (iPhone, Android and Android TV). The app asks `GET /api/v1/auth/methods` and reports only while this is set |
| `ERROR_REPORTS_ENVIRONMENT` | `production` | The environment every report is filed under, the forwarded ones too. Set without any DSN, it stops startup |

## Notifications

The native iPhone app's notifications go from Movie Night straight to
Apple's push service (APNs), signed with your team's APNs key: no push
service in between. Off while `APNS_KEY_BASE64` is empty; with it, the
other three are required. The kinds (each switched off per profile in the
app's Profile → Notifications): a request ready to watch, a new episode of
a show being watched (the digests' rule), a kid asking for a title, and a TV
asking to sign in to the account (at most one a minute per account). The
last two go to grown-ups only; a kid's profile switches its own two. The
worker sends the first three every minute; the api sends the TV's at once.

| Setting | Default | What it does |
|---|---|---|
| `APNS_KEY_BASE64` | (empty) | The APNs auth key (the `.p8` file from Apple), base64 on one line: `base64 -w0 AuthKey_XXXXXXXXXX.p8` |
| `APNS_KEY_ID` | (empty) | The key's 10-character id |
| `APNS_TEAM_ID` | (empty) | Your Apple team id |
| `APNS_TOPIC` | (empty) | The iPhone app's bundle id |

## Search

| Setting | Default | What it does |
|---|---|---|
| `MEILI_BASE_URL` | required | The Meilisearch container: `http://meilisearch:7700` with the compose file |
| `MEILI_EMBEDDER_MODEL` | `BAAI/bge-base-en-v1.5` | The embedding model Meilisearch runs for search by meaning. Changing it re-embeds everything |
| `MEILI_SEMANTIC_RATIO` | `0.8` | 0 = keywords only, 1 = meaning only |
| `SEARCH_MAX_HITS` | `1000` | The most matches one search can page through in a section (Meilisearch's `pagination.maxTotalHits`, set on both indexes at each library sync and catalog build). A technical limit ([limits](limits.md#technical-limits-not-usage-caps)): a section that stops there says so |
| `SEARCH_MAX_PAGES` | `25` | The last page of one search ("Show more" stops there, and the answer says so: "That's as far as one search goes (page 25); add words to narrow it down."). Page N holds every match of pages 1 to N, so it reads TMDB's search pages 1 to N for each wording: a deep page not in the 10-minute cache costs up to 2 x N TMDB calls (25: at most 50). At most 500 (TMDB's last). A technical limit ([limits](limits.md#search-and-the-ais-best-guess)) |
| `CATALOG_ENABLED` | `true` | Search also covers every TMDB title with enough votes (the "catalog" index, rebuilt every Sunday) |
| `CATALOG_MOVIE_MIN_VOTES`, `CATALOG_TV_MIN_VOTES` | `5` | Votes a title needs to be in the catalog (5: about 200,000 titles) |
| `HIDE_ADULT_TITLES` | `false` | `true` leaves out what TMDB marks adult, in search, the catalog, Home, Discover and smart lists |
| `TMDB_LANGUAGE` | `en-US` | TMDB's language for titles and plots |
| `WATCH_REGION` | `US` | The country for "where to watch", streaming-service rows and age ratings: the title page's, and the one a kid's profile is held to (else the US one; see [Profiles](profiles.md#kids-profiles)) |

## Pictures

TMDB's posters, backdrops, stills, photos and logos are kept on this
server and served from it at `/img/{size}/{file}`; browsers and the phone
app never load them from TMDB. How it works, the sizes and what happens
when TMDB fails: [limits](limits.md#pictures).

| Setting | Default | What it does |
|---|---|---|
| `IMAGE_DIR` | set in the compose file (`/images`) | The folder that holds the pictures, writable by the api and the worker: the `movienight-images` volume, mounted into both. It is a cache that can always be fetched again, so it needs no backup. Required: a folder that is missing or can't be written stops the api at start |
| `IMAGE_STORE_MAX_GB` | `50` | The store's disk budget, in GB. Reached, the worker's fill-in stops (and logs it) and new pictures are still shown but no longer kept. The whole search catalog takes about 30 GB |
| `IMAGE_FILL_ENABLED` | `true` | The worker fills the store in ahead of time, hourly until done: library titles, then every title Movie Night has shown, newest first, then the search catalog (with `CATALOG_ENABLED`). `false`: pictures are kept only as people browse |
| `IMAGE_FILL_PER_SECOND` | `3` | The most pictures the fill-in fetches from TMDB a second, one at a time. At 3 the first full fill takes about two days |

## Server and Docker

| Setting | Default | What it does |
|---|---|---|
| `RUN_JOBS` | `true` | Read by the worker only (the API never runs jobs): `false` runs no schedule; the queued work (webhook plays syncs, Jellyfin marks, AI rows) still runs |
| `DATABASE_URL` | set in the compose file | `postgresql://user:password@host:5432/movienight`, built from `POSTGRES_PASSWORD`. The compose file's value beats `.env`. The Python version's `postgresql+psycopg://` form is refused with a message |
| `VALKEY_URL` | set in the compose file | The shared Valkey (`redis://default:<VALKEY_PASSWORD>@valkey:6379/0`): caches, the counts of wrong passwords, PINs and TV codes, the TV pairing limit, the OIDC sign-in's state and the work queues the API hands the worker. Every API replica and worker must use the same one. Nothing in it needs a backup |
| `WEB_DIR` | set in the image (`/app/web`) | The website's files (`web/`) |
| `KODI_ADDON_DIR`, `JELLYFIN_PLUGIN_DIR` | set in the image | The Kodi add-on's and the Jellyfin plugin's folders, served at `/kodi/` and `/jellyfin/`. Unset: that download answers 503 naming the setting |
| `AI_NETWORK_NAME` | `movienight-ai` | Read by the compose file: the external Docker network api and worker join to reach an AI container. Create it once (`docker network create movienight-ai`), even without AI |
| `LOG_MAX_SIZE` | `10m` | Read by the compose file: each container's log file is rotated at this size (Docker's `json-file` `max-size`) |
| `LOG_MAX_FILES` | `5` | ... and at most this many files are kept, the oldest dropped first. With the defaults a container's log is at most 50 MB; it all goes when the container is replaced. What the app writes there: [limits](limits.md#data-kept-and-data-deleted) |

The server reads only its environment, never a file of its own.

Names an `.env` from the Python version may still have, read by nothing
now and safe to delete: `SESSION_SECRET`, `TRAKT_EXPORT_DIR`,
`SEERR_API_USER`, `SEERR_BASE_URL`, `SEERR_API_KEY` (requests go to Radarr
and Sonarr directly now), `MOVIENIGHT_DISABLE_SCHEDULER`, `MOVIENIGHT_NO_ENV_FILE`,
`SEARCH_AI_DAILY_LIMIT`, `MDBLIST_DAILY_BUDGET`.

## What turns each feature on

| Feature | Needs | Without it |
|---|---|---|
| Media libraries (Play here from your own folders) | `MEDIA_URL` + `MEDIA_SECRET`, and the `media` service | Titles play only from Jellyfin, if it is set up |
| Jellyfin as a source, its library sync and plays sync | the four `JELLYFIN_*` settings | No Jellyfin library, plays or sign-in to Jellyfin |
| Plays from Jellyfin into history | each person connects Jellyfin in Profile | Their plays don't come in |
| Instant plays (Webhook plugin) and progress (Movie Night plugin) | `JELLYFIN_WEBHOOK_SECRET` | 503; plays still arrive within 5 minutes |
| Requests | the four `RADARR_*` settings (films), the four `SONARR_*` (shows), or `DRY_RUN=true` | No Request button for that kind of title |
| MDBList lists, outside scores, search fallback | `MDBLIST_API_KEY` | Lists page shows what was copied before (or nothing) |
| "Picked for you" rows, the digests' wording | `LITELLM_API_KEY` + `LITELLM_MODEL` | No AI rows; digests use plain wording |
| AI best guess in search | `SEARCH_AI_MODEL` + `LITELLM_API_KEY` | No "Best guess" section |
| Digest emails | `SMTP_HOST`, or `SMTP2GO_API_KEY_FILE` with `MAIL_SENDER=smtp2go` | No emails |
| Password autofill in the iPhone app | `APPLE_APP_ID` and an app build naming your host | The app signs in without autofill |
| Expo Go sign-in | `APP_DEV_REDIRECTS=true` | Only the real app (`movienight://`) can sign in |
| Search online in the player | nothing for Podnapisi and Gestdown; `OPENSUBTITLES_API_KEY`, `SUBDL_API_KEY`, `SUBSOURCE_API_KEY`, `JIMAKU_API_KEY` for the others | `SUBTITLE_SOURCES=none`: no Search online |
| Notifications to the iPhone app | the four `APNS_*` settings | No notifications |
| Error reports | `ERROR_REPORTS_SERVER_DSN`, `ERROR_REPORTS_WEB_DSN`, `ERROR_REPORTS_APP_DSN` | Errors go only to the log |
| Pictures kept ahead of time | `IMAGE_FILL_ENABLED` (on by default) | Each picture is kept the first time someone sees it |
| Admin pages and buttons (Libraries, Jellyfin library rescan, sync every MDBList list, removing a catalog list) | `OWNER_USERNAME`, `ADMIN_USERS` | Hidden |
