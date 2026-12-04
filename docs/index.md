---
hide: [navigation, toc]
---

<div style="text-align:center" markdown>
![](images/icon.png){ width="96" }

# Movie Night

A self-hosted movie and TV tracker that plays your own films and shows.
Watch history, ratings, lists, requests and "what's next", on the web, iPhone, Android, Android TV, Apple TV, Kodi and Jellyfin.

[Self-host it](self-hosting.md){ .md-button .md-button--primary } [View on GitHub](https://github.com/ifedan-ed/movienight){ .md-button }
</div>

<div style="display:flex;gap:10px;justify-content:center;flex-wrap:wrap;margin:28px 0" markdown>
![Home](images/phone-01-home.jpg){ width="200" }
![Discover](images/phone-02-discover.jpg){ width="200" }
![Search](images/phone-04-search.jpg){ width="200" }
</div>
<p style="text-align:center"><small>Screenshots use a made-up demo catalog: every title and picture in them is invented.</small></p>

## What you get

<div class="grid cards" markdown>

-   Your own watch diary

    Films and episodes you've watched, ratings from 1 to 10 with a short comment, a watchlist, favourites and lists of your own.

-   Shows, season by season

    Tick off episodes, heart and rate single episodes, and see what's up next in everything you follow.

-   Home that knows your server

    Recently added, up next, trending, coming soon, "because you watched" and AI-picked themes (optional).

-   Search by plot

    Describe the film you half remember; with an AI endpoint set up, Movie Night names its best guess.

-   Your own libraries

    Point it at your film and show folders: it matches them to TMDB and plays them in the browser, converting only what the browser can't play.

-   Jellyfin, if you have it

    Library sync, Jellyfin plays added to your history, ticks sent back, and a plugin for progress from any Jellyfin app.

-   In step with Jellyfin

    Watch in Movie Night, Jellyfin, Infuse or Kodi: each knows where you stopped and what you finished.

-   Requests

    Ask for a film, a show, a season or single episodes through Radarr and Sonarr (optional) and follow it from requested to downloading to available.

-   Apps for every screen

    A native iPhone app with notifications, an Android app, a native Android TV app with its own search keyboard and Up next, and a native Apple TV app.

-   Private

    No ads, no analytics, no tracking. Everything stays on your server, and everyone can download their own data.

</div>

![Movie Night on an iPad](images/tablet-home.jpg)

## How it works

![How Movie Night fits together](images/architecture.svg)

Movie Night is one Docker Compose stack behind your own reverse proxy: a small Go server (an `api` that serves, a `worker` that runs the background jobs and a `media` service that scans and plays your files with ffmpeg, from one image), Postgres for everyone's data, Meilisearch for search and Valkey for shared caches and queues. Titles and artwork come from [TMDB](https://www.themoviedb.org/) (a free API key), and your films and shows from your own folders, or from a Jellyfin server. Radarr and Sonarr, MDBList, an OpenAI-compatible AI endpoint and SMTP are optional.

People sign in with a username and password you give them, with your OIDC provider (Authentik, Keycloak, Pocket ID, ...), or either, on the website and in the phone apps; a TV signs in with a code. The Kodi add-on and Jellyfin plugin use their own device tokens. Each person's days and digest weeks follow the time zone their browser or phone reports, or one they pick in Profile.

!!! note "A watch diary, not a media source"
    Movie Night does not host, provide, download or index films or television for anyone else. It keeps what you and your people enter, and plays only files you already have: your own folders, or a Jellyfin server you control.

<small>This product uses the TMDB API but is not endorsed or certified by TMDB.</small>
