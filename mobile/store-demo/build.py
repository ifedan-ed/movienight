"""Builds the demo server the App Store screenshots are taken against.

  python3 -I store-demo/build.py OUT_DIR [--base URL] [--no-art]

OUT_DIR gets a static copy of the Movie Night API (/api/v1/...) as JSON
files, in the shapes the real server answers, for the made-up catalog in
catalog.py, plus the art art.py draws. A web server serves OUT_DIR under
BASE, answering /api/v1/x with x.json (query strings ignored). The test
build then signs in to BASE (movienight://e2e-signin?server=BASE&token=...)
and shows only invented titles and artwork. See README.md.
"""
import argparse
import json
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import art  # noqa: E402
import catalog  # noqa: E402

BASE = "https://movienight.example.com/store-demo"
# The household's one profile, the account's own (the Apple TV screenshots).
PROFILE = {"id": 1, "name": "Sam", "avatar": "", "colour": "#e50914", "active": True, "kid": False,
           "pin": False, "owner": True, "requests": "on"}

GENRES = {"movie": ["Action", "Adventure", "Animation", "Comedy", "Crime", "Documentary", "Drama", "Family", "Fantasy",
                    "History", "Horror", "Music", "Mystery", "Romance", "Science Fiction", "Thriller", "War", "Western"],
          "tv": ["Animation", "Comedy", "Crime", "Drama", "Family", "Mystery", "Science Fiction"]}


def media(t):
    return "tv" if "seasons" in t else "movie"


def person_ids():
    """Each made-up actor's id, the same on every title they are in (the
    Apple TV app opens a person's page from a title's cast)."""
    names = sorted({n for t in catalog.MOVIES + catalog.SHOWS for n, _ in t["cast"]})
    return {n: 800000 + i for i, n in enumerate(names)}


PERSON = person_ids()
# A season's episodes, named in turn (invented, like everything here).
EPISODE_NAMES = ["Low Tide", "The Long Way Round", "Signals", "Harbour Lights", "What the Map Forgot", "Night Shift",
                 "Cold Open", "The Second Key", "Small Hours", "Undertow", "Paper Moons", "Homecoming"]


def pic(t, kind, base):
    return f"{base}/art/{t['id']}-{kind}.jpg"


def state(t):
    return {"in_library": t.get("library", False), "jellyfin_id": None, "jellyfin_url": None, "request": None,
            "progress": None, "requested_at": None, "watchlist": t.get("watchlist", False),
            "watched": t.get("watched", 0), "rating": t.get("rating"), "favorite": t.get("favorite", False)}


def card(t, base, full=False, label=None):
    m = media(t)
    return {**state(t), "key": f"{m}:{t['id']}", "media_type": m, "tmdb_id": t["id"], "title": t["title"],
            "year": t["year"], "poster": pic(t, "poster", base), "backdrop": pic(t, "backdrop", base), "vote": t["vote"],
            "overview": t["overview"] if full else None, "genres": t["genres"] if full else None,
            "hero_label": label, "request_status": None, "media_status": None, "requested_by": None}


def detail(t, base):
    m = media(t)
    tv = m == "tv"
    seasons = [{"number": i + 1, "name": f"Season {i + 1}", "episodes": n, "air_date": f"{t['year'] + i}-03-01",
                "poster": pic(t, "poster", base), "status": None, "watched": 0} for i, n in enumerate(t.get("seasons", []))]
    return {
        "key": f"{m}:{t['id']}", "media_type": m, "tmdb_id": t["id"], "title": t["title"], "original_title": t["title"],
        "year": t["year"], "release_date": f"{t['year']}-04-18", "poster": pic(t, "poster", base),
        "backdrop": pic(t, "backdrop", base), "overview": t["overview"], "genres": t["genres"],
        "runtime": t.get("runtime") or 48, "vote": t["vote"], "vote_count": 1200 + (t["id"] % 97) * 31, "imdb_id": None,
        "tagline": t["tagline"], "status_text": "Returning Series" if tv else "Released", "ongoing": tv,
        "certification": t["cert"], "directors": t["people"], "director_label": "Created by" if tv else "Directed by",
        "writers": t["people"], "cast": [{"id": PERSON[n], "name": n, "character": c, "photo": None} for n, c in t["cast"]],
        "studios": [] if tv else [t["studio"]], "networks": [t["studio"]] if tv else [], "languages": ["English"],
        "trailer": None, "providers": {"stream": [], "rent": [], "buy": [], "link": None}, "collection": None,
        "seasons": seasons, "number_of_seasons": len(seasons) or None,
        "number_of_episodes": sum(t.get("seasons", [])) or None,
        "last_episode": {"season": len(seasons), "episode": t["seasons"][-1], "name": "Low Tide", "air_date": f"{t['year'] + len(seasons) - 1}-05-10"} if tv else None,
        "next_episode": None, "imdb_url": None, "tmdb_url": f"{base}/title/{m}/{t['id']}", "jellyfin_url": None, "state": state(t),
        "scores": None, "community": {"average": None, "count": 0, "mine": None, "others": []},
        "watches": [], "lists": [], "resume": None,
    }


def write(out, path, data):
    f = out / (path.strip("/") + ".json")
    f.parent.mkdir(parents=True, exist_ok=True)
    f.write_text(json.dumps(data, ensure_ascii=False))


def build(out: Path, base: str, draw: bool):
    all_ = catalog.MOVIES + catalog.SHOWS
    by_id = {t["id"]: t for t in all_}
    c = lambda t, **k: card(t, base, **k)  # noqa: E731
    api = "api/v1"

    # Art
    if draw:
        (out / "art").mkdir(parents=True, exist_ok=True)
        jobs = [(t, k) for t in all_ for k in ("poster", "backdrop")]
        with ThreadPoolExecutor(8) as ex:
            list(ex.map(lambda j: art.render(j[0], j[1], out / "art" / f"{j[0]['id']}-{j[1]}.jpg"), jobs))

    watched = [t for t in all_ if t.get("watched")]
    rated = [t for t in all_ if t.get("rating")]
    write(out, f"{api}/me", {
        "user": "sam", "display_name": "Sam Rivera", "email": None, "is_admin": False,
        "stats": {"movies": 214, "movie_plays": 236, "episodes": 1180, "shows": 41, "hours": 1342, "this_year": 58,
                  "ratings": 96, "watchlist": 18},
        "jellyfin": {"linked": True, "can_play": True, "user_name": "sam", "linked_at": "2026-06-01T18:00:00Z",
                     "server": None, "quick_connect": None, "plays_notice": None},
        "features": {"requests": True, "mdblist": False, "ai": True, "email": True, "dry_run": False},
        "scrobble_token_set": True,
        "limits": {"text_max_chars": 5000, "search_max_chars": 200, "name_max_chars": 300, "reported_max_chars": 500, "batch_max_items": 1000},
        "admin_notices": [],
        # The profile in use (the Apple TV app names its profile tab after
        # it); one profile, so the TV goes straight to Home.
        "profile": PROFILE, "profile_count": 1})
    write(out, f"{api}/profiles", {"items": [PROFILE], "active": PROFILE["id"]})
    write(out, f"{api}/history", {"items": [], "more": False, "page": 1, "total": 0})

    # Home: the rows the real server offers, without the streaming-service rows.
    rows = [("recent", "Recently added"), ("watchlist", "Plan to watch"), ("ai", "Picked for you"),
            ("trending", "Trending now"), ("upcoming", "Coming soon"), ("unwatched", "In your library, not watched yet")]
    write(out, f"{api}/home", {"tab": "for_you", "rows": [{"key": k, "title": n, "multi": k == "ai", "style": "poster"} for k, n in rows]})
    hero = [t for t in all_ if t.get("hero")] + [by_id[i] for i in (900016, 900007, 910003, 900018, 900020, 910007)]
    labels = ["New in your library", "New in your library", "Trending now", "New episodes", "Picked for you", "New in your library", "New episodes"]
    write(out, f"{api}/hero", {"items": [c(t, full=True, label=labels[i]) for i, t in enumerate(hero)]})

    def row(key, title, items):
        return {"id": key, "title": title, "kicker": None, "subtitle": None, "style": "poster",
                "items": [c(t) for t in items], "more": None, "list_id": None, "group": None}
    lib = [t for t in all_ if t.get("library")]
    pools = {
        "recent": lib[:14],
        "watchlist": [t for t in all_ if t.get("watchlist")] + [by_id[i] for i in (900017, 900021, 910002, 900026)],
        "trending": [by_id[i] for i in (900002, 900019, 900006, 910001, 900009, 900021, 910005, 900027, 900010, 900004)],
        "upcoming": [by_id[i] for i in (900026, 900027, 900019, 900024, 910002, 900009)],
        "unwatched": [t for t in lib if not t.get("watched")],
    }
    for k, n in rows:
        if k == "ai":
            write(out, f"{api}/rows/ai", {"rows": [
                {**row(f"ai:{i}", name, [by_id[x] for x in ids]), "kicker": "Picked for you"}
                for i, (name, ids) in enumerate(catalog.AI_ROWS)], "note": None})
        else:
            write(out, f"{api}/rows/{k}", {"rows": [row(k, n, pools[k])], "note": None})

    # Discover and genres
    write(out, f"{api}/genres", {"genres": [{"id": 9000 + i, "name": g} for i, g in enumerate(GENRES["movie"])]})
    popular = sorted(catalog.MOVIES, key=lambda t: (-t["year"], -t["vote"]))
    write(out, f"{api}/discover", {"title": None, "items": [c(t) for t in popular], "more": False, "page": 1, "note": None})

    # Search ("space", as the screenshot flow types it)
    hits = [t for t in all_ if "space" in t["title"].lower()] + [by_id[900002], by_id[900017], by_id[900009]]
    hits = list({t["id"]: t for t in hits}.values())
    write(out, f"{api}/search", {
        "library": [c(t) for t in hits if t.get("library")], "tmdb": [c(t) for t in hits if not t.get("library")],
        "people": [], "first": "library", "corrected": None, "ai": False, "page": 1,
        "more": {"library": False, "tmdb": False, "people": False}, "note": None})
    # items: the phone's describe-a-plot search; matches: the Apple TV's best guess.
    write(out, f"{api}/search/ai", {"items": [], "matches": [], "note": None})

    # Titles
    for t in all_:
        m, p = media(t), f"{api}/title/{media(t)}/{t['id']}"
        write(out, p, detail(t, base))
        write(out, f"{p}/status", state(t))
        write(out, f"{p}/scores", {"scores": None, "note": None})
        write(out, f"{p}/lists", {"lists": [{"id": l["id"], "name": l["name"], "in_list": t["id"] in l["items"]} for l in catalog.LISTS if l["group"] == "mine"]})
        same = [x for x in all_ if x is not t and set(x["genres"]) & set(t["genres"])]
        write(out, f"{p}/related", {"recommendations": [c(x) for x in same[:12]], "collection": None})
        if m == "tv":
            write(out, f"{api}/title/tv/{t['id']}/next", {"next": {"season": 1, "episode": 1, "label": "Play S01E01", "favorite": False, "rating": None}})

    # Lists
    def posters(ids):
        return [pic(by_id[i], "poster", base) for i in ids[:5]]
    wl = pools["watchlist"]
    favs = [by_id[i] for i in (900005, 900016, 900001, 900018, 910003)]
    write(out, f"{api}/lists", {
        "watchlist": {"count": 18, "posters": [pic(t, "poster", base) for t in wl[:5]]},
        "favorites": {"count": 12, "posters": [pic(t, "poster", base) for t in favs]},
        "ratings": {"count": 96, "posters": [pic(t, "poster", base) for t in (rated + watched)[:5]]},
        "lists": [{"id": l["id"], "name": l["name"], "description": None, "kind": "list", "source": "own", "origin": None,
                   "group": l["group"], "by": l["by"], "likes": 0, "count": len(l["items"]),
                   "movies": sum(1 for i in l["items"] if i < 910000), "shows": sum(1 for i in l["items"] if i >= 910000),
                   "posters": posters(l["items"]), "pinned": l["id"] == 501, "starred": l["id"] in (502, 601),
                   "editable": l["group"] == "mine", "deletable": l["group"] == "mine"} for l in catalog.LISTS]})

    # The Apple TV app's other pages (its App Store screenshots and the
    # walk through them): each list's items, the personal collections,
    # requests, a show's seasons and a person's titles.
    page = lambda items: {"items": [c(t) for t in items], "more": False, "page": 1, "note": None, "count": len(items)}  # noqa: E731
    for l in catalog.LISTS:
        items = [by_id[i] for i in l["items"]]
        write(out, f"{api}/lists/{l['id']}", {
            **page(items), "id": l["id"], "name": l["name"], "description": None, "kind": "list", "group": l["group"],
            "by": l["by"], "pinned": l["id"] == 501, "starred": l["id"] in (502, 601), "editable": l["group"] == "mine",
            "movies": sum(1 for i in l["items"] if i < 910000), "shows": sum(1 for i in l["items"] if i >= 910000),
            "not_shown": 0})
    write(out, f"{api}/collection/watchlist", page(wl))
    write(out, f"{api}/collection/favorites", page(favs))
    write(out, f"{api}/collection/ratings", page((rated + watched)[:12]))
    asked = [(by_id[900026], "pending"), (by_id[910002], "processing"), (by_id[900019], "available")]
    write(out, f"{api}/requests", {**page([t for t, _ in asked]),
                                   "items": [{**c(t), "request": r, "request_status": "requested"} for t, r in asked]})
    for t in catalog.SHOWS:
        for n, count in enumerate(t["seasons"], start=1):
            seen = t.get("watched", 0) and n == 1
            write(out, f"{api}/title/tv/{t['id']}/season/{n}", {
                "show_id": t["id"], "number": n, "name": f"Season {n}", "overview": t["overview"], "can_request": False,
                "episodes": [{"number": k, "name": EPISODE_NAMES[(k - 1 + n) % len(EPISODE_NAMES)],
                              "overview": f"Episode {k} of {t['title']}.", "still": pic(t, "backdrop", base),
                              "runtime": t.get("runtime") or 48, "vote": t["vote"], "aired": True,
                              "air_date": f"{t['year'] + n - 1}-03-{min(k, 28):02d}", "in_library": t.get("library", False),
                              "watched": 1 if seen and k <= 3 else 0, "favorite": False, "rating": None, "request": None}
                             for k in range(1, count + 1)]})
    for name, pid in PERSON.items():
        theirs = [t for t in all_ if any(n == name for n, _ in t["cast"])]
        write(out, f"{api}/person/{pid}", {"name": name, "photo": None, "biography": f"{name} is an actor in this demo catalogue.",
                                           "birthday": None, "place_of_birth": None, "known_for": "Acting",
                                           "items": [c(t) for t in theirs]})


if __name__ == "__main__":
    ap = argparse.ArgumentParser()
    ap.add_argument("out", type=Path)
    ap.add_argument("--base", default=BASE)
    ap.add_argument("--no-art", action="store_true")
    a = ap.parse_args()
    build(a.out, a.base.rstrip("/"), not a.no_art)
    print(f"built {sum(1 for _ in a.out.rglob('*.json'))} JSON files, {sum(1 for _ in a.out.rglob('*.jpg'))} pictures in {a.out}")
