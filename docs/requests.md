# Requests

A film or show that isn't in your library has a Request button. Movie Night adds a film to Radarr and a show to Sonarr, has them search for it, and follows it until it can be played. Movie Night keeps who asked for what itself; Radarr and Sonarr say how far each title is.

![How a request goes: Movie Night adds the title to Radarr or Sonarr, which send the release to the download client; Movie Night reads back the queue, their lists and their history, and scans its library after an import.](images/request-flow.svg)

## What people see

The button on a title page goes through these states:

![The title page's button: Request, then Requested · waiting for a release, then Downloading 40% · 60 min left, then Available.](images/request-states.png){ width="420" }

| The button | What it means |
|---|---|
| Request | Nothing of it is asked for or here |
| Requested · waiting for a release | Radarr or Sonarr wants it and hasn't found a release yet |
| Downloading 40% · 60 min left | It is in their queue, with how far it is and the soonest finish |
| Available | They have the file; the library has it within a couple of minutes |
| Play | It is in the library |

While a title is requested or downloading, its page asks every few seconds and moves on by itself; once it is Available, every 15 seconds until it plays (for up to 5 minutes). Cards everywhere else show the same badge, at most a couple of minutes behind.

Movie Night reads Radarr's and Sonarr's history every minute. A file they imported, deleted or renamed starts a scan of the media libraries of that kind (films or shows) and a sync of Jellyfin's library, so a title usually plays a minute or two after the import. Several imports close together share one Jellyfin sync, and a Jellyfin sync starts at most every 2 minutes. Nothing needs setting up in Radarr or Sonarr for this.

A show can be requested whole from its page (every season but the specials), a season at a time, or one episode at a time. On a season page each episode that isn't in the library has its own Request, and the season has Request season while any of its episodes is left to ask for. An asked episode reads Requested, Downloading or Available in its row. Up next offers the season of a new episode nobody has yet, and its card turns to Play within minutes of the episode reaching the library.

How the kinds of request fit together, all in Sonarr's own settings:

| Asked for | What Sonarr is told |
|---|---|
| A show Sonarr doesn't have, whole or some seasons | Added with those seasons monitored, and their missing episodes searched for |
| Single episodes of a show Sonarr doesn't have | Added with nothing monitored, then those episodes monitored and searched for. Nothing else of the show downloads by itself |
| Seasons of a show Sonarr has | Those seasons monitored (which takes in all their episodes) and searched for |
| Episodes of a show Sonarr has | Those episodes monitored and searched for |
| An episode Sonarr wants already (its season is monitored, or it was asked for) or has the file of | Nothing: "Already requested", and no new request is kept |

A show Sonarr has just added lists its episodes a few seconds later, once it has read them; a request for single episodes waits up to 20 seconds for that. Movie Night numbers episodes as TMDB does and Sonarr as TheTVDB does. They agree for nearly every show; an episode Sonarr doesn't list under that number is refused by name ("Sonarr: doesn't list S01E13 of this show; ask for the season instead"), and no episode is monitored.

On the Requests page an episode request names its episodes (S1 E3, E4) and opens its season page. It reads Available once every asked episode can be played here: the worker checks open episode requests every minute (the arr-imports job, after its scan and sync), against Movie Night's own libraries and Jellyfin's. A film or season request reads its title's status in Radarr or Sonarr, as before.

Profile → Requests lists everyone's requests, newest first, or only yours, with who asked and how far each title is. A kid's profile asks a grown-up first (see [Profiles](profiles.md#kids-profiles)), episodes included; the request is kept as the kid's, with who approved it. A kid who asks for more of the same show before a grown-up has answered adds it to the one waiting request (the whole show, if either ask was).

## Setting it up

You need Radarr for films, Sonarr 4 for shows, or both. Either can be left out; that kind of title then has no Request button. Movie Night talks to them with their API keys (Settings → General in each).

| Setting | What it is |
|---|---|
| `RADARR_URL` | Radarr's address as Movie Night's containers reach it, e.g. `http://radarr:7878` |
| `RADARR_API_KEY` | Radarr's API key |
| `RADARR_ROOT_FOLDER` | The root folder new films go in, exactly as Radarr lists it, e.g. `/data/media/movies` |
| `RADARR_QUALITY_PROFILE` | The quality profile's id, a number |
| `SONARR_URL`, `SONARR_API_KEY`, `SONARR_ROOT_FOLDER`, `SONARR_QUALITY_PROFILE` | The same for Sonarr |

Each service takes all four or none. There is no default folder or profile: requests land where you said. To see the folders and the profile ids, and to check the settings name real ones, run:

```sh
docker compose exec api admin arr check
```

Films are added monitored, with "released" as the minimum availability (Radarr waits for a real release rather than a cinema recording), and searched for at once. Shows are added with season folders and the asked seasons monitored, and their missing episodes searched for at once; a show added for single episodes has only those monitored. Sonarr finds shows by TheTVDB id, which Movie Night reads from TMDB; a show TMDB has no TheTVDB id for can't be requested.

With `DRY_RUN=true` nothing is sent: the request is kept and the button says it was a test.

## Coming from Seerr

Movie Night used to send requests through Seerr. To keep the history Seerr has, import it once while Seerr still runs. Seerr's API key goes on standard input so it never lands in your shell history:

```sh
docker compose exec -T api admin import seerr-requests -url http://seerr:5055 -dry < seerr-api-key.txt   # what it would do
docker compose exec -T api admin import seerr-requests -url http://seerr:5055 < seerr-api-key.txt
```

Each Seerr user's requests go to the person who had that Seerr user in Movie Night. When the report names a Seerr user it has no person for, run it again with `-map SEERR_USER_ID=USERNAME` (several separated by commas; `admin user list` shows the names). Running it again adds nothing twice. Requests still waiting for approval in Seerr were never sent anywhere and are not imported. Seerr's declined and failed requests come in as history.

Then Seerr can be switched off. Its settings (`SEERR_BASE_URL`, `SEERR_API_KEY`) are read by nothing now.

## The API

The website, the iPhone and Android apps and the TV app send requests the same way.

`POST /api/v1/title/{media}/{tmdb_id}/request`, with a body for shows only:

| Body | Asks for |
|---|---|
| none, or `{}` | A film, or a whole show |
| `{"seasons": [2, 3]}` | Those seasons |
| `{"episodes": [{"season": 1, "episode": 3}]}` | Those episodes (TMDB's numbering, as the season page lists them) |
| both | Both |

The answer is `{"ok": true, "already": false, "state": {...}, "episodes": [{"season": 1, "episode": 3, "request": "pending"}]}`: `already` is true when Sonarr wanted or had everything asked for; `state` is the title's, as `GET .../status` gives it; `episodes` is there only when episodes were asked for, each with its status. Refusals come as `{"detail": "..."}`: 422 for an episode Sonarr doesn't list, 503 when Sonarr isn't set up, 403 on a kid's profile whose requests are off.

`GET /api/v1/title/tv/{tmdb_id}/season/{n}` gives each episode a `request` (`pending`, `processing`, `available`, `approval` for a kid's ask waiting for a grown-up, or null), read from Sonarr live and shared by everyone for 5 seconds, and the season `can_request` (Sonarr is set up and this profile may ask). An episode with `in_library` false and `request` null can be requested.

`GET /api/v1/requests` gives each request's `request_seasons` and `request_episodes` (left out when empty: the whole show, or a film). `GET /api/v1/approvals` gives each waiting kid's request its `seasons` and `episodes`.
