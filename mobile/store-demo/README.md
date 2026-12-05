# The App Store screenshots' made-up catalog

App Review rejected the first screenshots under guideline 4.1(a) (November
2026) because they showed real films' posters and stills. The screenshots are
now taken against this demo server instead: every title, person, studio and
picture is invented (`catalog.py`, checked against TMDB for name clashes)
and drawn from shapes (`art.py`, open-licence Google fonts).

- `build.py OUT [--base URL]` writes the API answers the phone's screenshot
  screens and every Apple TV screen ask for (a person, a season, each list's
  items, the collections, requests; no playback: the folder is static and
  answers no POST) (`api/v1/...json`, same shapes as the real server) and the
  art (`art/<id>-poster.jpg`, `-backdrop.jpg`). Needs Python 3 with Pillow
  and `google-chrome`.
- Served read-only at `https://movienight.example.com/store-demo/` from
  `/var/www/movienight-store-demo` (Caddy: `handle_path /store-demo/*`,
  `try_files {path}.json {path}`). Rebuild and copy there after a change:
  `python3 -I store-demo/build.py /var/www/movienight-store-demo`.
- `.maestro/shared/signin-demo.yaml` signs a test build in to it with
  `movienight://e2e-signin?token=store-demo&server=<that address>` (test
  builds only). `.maestro/store/screenshots.yaml` uses it; run it with
  `store-screenshots-rerun.yml -F build_id=<e2e build>`. The Apple TV's
  screenshots: `TV_WALK_STORE=1 scripts/tv-walk.sh OUT_DIR` (ios/README.md).

Leave out real titles, studios, streaming services and rating sites here.
