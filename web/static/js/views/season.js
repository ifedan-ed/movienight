// One season of a show: every episode with a tick (tap to mark it watched;
// it is marked played in your Jellyfin too), a heart (tap to like it) and
// stars (tap to rate it, 1 to 10 like a title) — that episode only, not the
// show — Play for episodes in the library, and Request for each episode
// that isn't there and for the whole season. ?episode=N (from Recently
// watched and History) opens that episode and scrolls to it.
import { episodeHeart, episodeStars } from "../actions.js";
import { get, limits, post } from "../api.js";
import { canRequest } from "../profiles.js";
import { back, go } from "../nav.js";
import { playTitle } from "../play.js";
import { setState, states, toast } from "../ui.js";
import { fmtDate, h, icon, img, swap } from "../util.js";

export default async function render(root, { params, query }) {
  const [showId, number] = params.map(Number);
  // The episode to open (from Recently watched or History), once.
  let focus = Number(query.get("episode")) || null;
  const key = `tv:${showId}`;
  // Season 0 is TMDB's specials.
  const seasonName = number === 0 ? "Specials" : `Season ${number}`;
  const title = h("h1", seasonName);
  // The show's name links to its page (an episode opened from Recently
  // watched comes here first; the show's heart and rating are there).
  const sub = h("a.sub.show-link", { href: `/title/tv/${showId}` });
  const chips = h("div.chips");
  const tools = h("div.season-tools");
  const list = h("div.episodes", h("div.loadmore", h("div.spin")));
  root.append(
    h("header.back-head", h("button.iconbtn", { onclick: () => back(`/title/tv/${showId}`), "aria-label": "Back" }, icon("left")),
      h("div.grow", title, sub)),
    chips, tools, list);

  let show, season;
  try {
    [show, season] = await Promise.all([
      get(`/api/v1/title/tv/${showId}`),
      get(`/api/v1/title/tv/${showId}/season/${number}`, { fresh: true }),
    ]);
  } catch (e) { swap(list, h("div.err-box", e.message)); return; }
  const c = { key, media_type: "tv", tmdb_id: showId, title: show.title, poster: show.poster };
  title.textContent = season.name || seasonName;
  sub.textContent = show.title;
  const info = (show.seasons || []).find((s) => s.number === number) || {};

  swap(chips, ...(show.seasons || []).map((s) => h("a.chip" + (s.number === number ? ".on" : ""), {
    href: `/title/tv/${showId}/season/${s.number}`,
    onclick: (e) => { e.preventDefault(); if (s.number !== number) go(`/title/tv/${showId}/season/${s.number}`, { replace: true }); },
  }, s.number === 0 ? "Specials" : `Season ${s.number}`)));

  const eps = season.episodes;
  const seenCount = () => eps.filter((e) => e.watched).length;

  async function mark(list, watched) {
    const before = list.map((e) => e.watched);
    list.forEach((e) => { e.watched = watched ? Math.max(1, e.watched) : 0; });
    paint();
    try {
      // BATCH_MAX_ITEMS episodes a call (the server's request size), as many calls as the season needs.
      const per = (await limits()).batch_max_items || 500;
      for (let i = 0; i < list.length; i += per) {
        await post(`/api/v1/title/tv/${showId}/episodes`, { episodes: list.slice(i, i + per).map((e) => ({ season: number, episode: e.number })), watched });
      }
      const st = states.get(key) || {};
      const delta = list.reduce((n, e, i) => n + (watched ? (before[i] ? 0 : 1) : (before[i] ? -1 : 0)), 0);
      setState(key, { watched: Math.max(0, (st.watched || 0) + delta) });
      if (list.length > 1) toast(watched ? `Marked ${list.length} episodes as watched` : `Unmarked ${list.length} episodes`);
    } catch (err) {
      list.forEach((e, i) => { e.watched = before[i]; });
      paint();
      toast(err.message, { error: true });
    }
  }

  // A request (the season, or one episode): sent, then the season read
  // again, so every episode shows what Sonarr now says of it (a season's
  // request takes in its episodes; an episode wanted already says so).
  async function request(btn, body, what) {
    btn.disabled = true;
    try {
      const res = await post(`/api/v1/title/tv/${showId}/request`, body);
      toast(res.already ? "Already requested" : `Requested ${show.title}, ${what}`);
      const fresh = await get(`/api/v1/title/tv/${showId}/season/${number}`, { fresh: true });
      for (const e of eps) {
        const f = fresh.episodes.find((x) => x.number === e.number);
        if (f) e.request = f.request;
      }
      if (body.seasons) info.status = info.status || "pending";
      paint();
    } catch (err) { btn.disabled = false; toast(err.message, { error: true }); }
  }

  // Requests are offered when Sonarr is set up here and this profile may ask.
  const requestable = season.can_request && canRequest();
  // An episode can be asked for when it is not here and nothing of it is.
  const askable = (e) => !e.in_library && !e.request;

  function paintTools() {
    const aired = eps.filter((e) => e.aired);
    const allSeen = aired.length && aired.every((e) => e.watched);
    const missing = eps.filter((e) => !e.in_library);
    // The season's chip: Request while some episode can still be asked
    // for; else how far the asked ones are.
    let chip = null;
    if (requestable && missing.length) {
      if (missing.some(askable)) {
        chip = h("button.chip", { onclick: (e) => request(e.currentTarget, { seasons: [number] }, seasonName.toLowerCase()) },
          icon("download"), `Request ${seasonName.toLowerCase()}`);
      } else if (missing.some((e) => e.request !== "available")) {
        const word = missing.some((e) => e.request === "processing") ? "Downloading"
          : missing.every((e) => e.request === "approval") ? "Asked a grown-up" : "Requested";
        chip = h("span.chip.on", icon("clock"), word);
      }
    }
    swap(tools,
      h("div.season-count", `${seenCount()} of ${eps.length} watched`),
      aired.length ? h("button.chip" + (allSeen ? ".on" : ""), { onclick: () => mark(allSeen ? aired : aired.filter((e) => !e.watched), !allSeen) },
        icon(allSeen ? "tickFill" : "tick"), allSeen ? "Season watched" : "Mark season watched") : null,
      chip);
  }

  // An episode's own request: Request when it can be asked for, else its
  // status. Nothing for an episode in the library.
  const EP_WORDS = { pending: ["clock", "Requested"], processing: ["download", "Downloading"], available: ["check", "Available"], approval: ["clock", "Asked a grown-up"] };
  function episodeRequest(e) {
    if (!requestable || e.in_library) return null;
    if (e.request) {
      const [ic, word] = EP_WORDS[e.request] || EP_WORDS.pending;
      return h("span.chip.small.on.ep-req", { role: "status" }, icon(ic), word);
    }
    return h("button.chip.small.ep-req", {
      "aria-label": `Request episode ${e.number}`,
      onclick: (ev) => { ev.preventDefault(); ev.stopPropagation(); request(ev.currentTarget, { episodes: [{ season: number, episode: e.number }] }, `episode ${e.number}`); },
    }, icon("download"), "Request");
  }

  function episodeRow(e) {
    const tick = h("button.tick" + (e.watched ? ".on" : ""), {
      "aria-label": e.watched ? `Mark episode ${e.number} unwatched` : `Mark episode ${e.number} watched`,
      "aria-pressed": String(!!e.watched), disabled: !e.aired && !e.watched,
      onclick: (ev) => { ev.preventDefault(); ev.stopPropagation(); mark([e], !e.watched); },
    }, icon(e.watched ? "tickFill" : "tick"));
    // The heart and the stars repaint only themselves, so an episode opened
    // to read its overview stays open.
    const heart = episodeHeart(showId, number, e);
    const stars = episodeStars(showId, number, e, { showTitle: show.title });
    const ov = e.overview ? h("p.ep-ov", e.overview) : null;
    const meta = [e.aired ? fmtDate(e.air_date) : e.air_date ? `Airs ${fmtDate(e.air_date, { weekday: "short", month: "short", day: "numeric" })}` : "Date to come",
      e.runtime ? `${e.runtime} min` : null, e.vote ? `★ ${e.vote}` : null].filter(Boolean).join(" · ");
    const row = h("div.ep" + (e.watched ? ".watched" : "") + (e.aired ? "" : ".upcoming"),
      h("div.ep-still", e.still ? h("img", { src: img(e.still, "w300"), alt: "", loading: "lazy" }) : null,
        e.in_library ? h("button.ep-play", { "aria-label": `Play episode ${e.number}`, onclick: (ev) => {
          ev.preventDefault(); ev.stopPropagation(); playTitle(c, { season: number, episode: e.number });
        } }, icon("play")) : null),
      h("div.ep-tx", h("b", `${e.number}. ${e.name}`), h("span", meta), episodeRequest(e)),
      h("div.ep-marks", tick, heart, stars), ov);
    row.id = `e${e.number}`;
    row.addEventListener("click", () => row.classList.toggle("open"));
    return row;
  }

  function paint() {
    paintTools();
    swap(list, ...(eps.length ? eps.map(episodeRow) : [h("div.empty", "No episodes listed yet.")]));
  }
  paint();
  if (focus) {
    const row = list.querySelector(`#e${focus}`);
    focus = null;
    if (row) {
      row.classList.add("open");
      // Below the sticky top bar, once the page is laid out.
      requestAnimationFrame(() => row.scrollIntoView({ block: "center" }));
    }
  }
  return { onShow: () => paintTools() };
}
