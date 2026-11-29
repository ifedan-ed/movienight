// Everything requested here (Radarr for films, Sonarr for shows), with how
// far each is and its download progress.
import { get } from "../api.js";
import { back, setQuery } from "../nav.js";
import { ago, h, icon, img, swap, until } from "../util.js";

// The line under a request: how far the title is now (Radarr's or
// Sonarr's word, media_status), else what became of the request itself
// (declined and failed are history from before Movie Night sent requests
// itself; dry_run is a test install's).
export function requestLine(c) {
  const word = (color, text) => h("strong", { style: { color: `var(--${color})` } }, text);
  // A request of single episodes is followed by itself: the show being in
  // the library, or downloading, may be other episodes of it.
  const episodes = (c.request_episodes || []).length > 0;
  if (episodes) {
    if (c.media_status === "available") return [word("ok", "Available"), ""];
    if (c.request_status === "dry_run") return [word("info", "Test mode"), "not sent"];
    if (c.media_status === "processing") return [word("accent", "Downloading"), ""];
    return [word("info", "Requested"), "waiting for a release"];
  }
  if (c.in_library) return [word("ok", "In your library"), ""];
  if (c.media_status === "available") return [word("ok", "Available"), "in the library within minutes"];
  if (c.progress) return [word("accent", `Downloading ${c.progress.percent}%`), c.progress.eta ? until(c.progress.eta) : ""];
  if (c.media_status === "partial") return [word("info", "Partly in your library"), ""];
  if (c.request_status === "declined") return [word("danger", "Declined"), ""];
  if (c.request_status === "failed") return [word("danger", "Failed"), ""];
  if (c.request_status === "dry_run") return [word("info", "Test mode"), "not sent"];
  if (c.media_status === "pending" || c.media_status === "processing") return [word("info", "Requested"), "waiting for a release"];
  return [word("info", "Requested"), "not in Radarr or Sonarr now"];
}

// askedLabel is what of a show was asked for: "Season 2", "Seasons 1, 3",
// "S1 E3, E4", or both; "" for a whole show (or a film).
export function askedLabel(seasons = [], episodes = []) {
  const parts = [];
  if (seasons.length) parts.push(`${seasons.length > 1 ? "Seasons" : "Season"} ${seasons.join(", ")}`);
  const bySeason = new Map();
  for (const e of episodes) bySeason.set(e.season, [...(bySeason.get(e.season) || []), e.episode]);
  for (const [n, eps] of bySeason) parts.push(`S${n} ${eps.map((e) => `E${e}`).join(", ")}`);
  return parts.join(" · ");
}

export function requestRow(c) {
  const [status, extra] = requestLine(c);
  const asked = askedLabel(c.request_seasons, c.request_episodes);
  // An episode request opens its season page, where its episodes are.
  const eps = c.request_episodes || [];
  const href = eps.length && eps.every((e) => e.season === eps[0].season)
    ? `/title/tv/${c.tmdb_id}/season/${eps[0].season}` : `/title/${c.media_type}/${c.tmdb_id}`;
  return h("a.trow", { href },
    h("span.thumb", c.poster ? h("img", { src: img(c.poster, "w154"), alt: "", loading: "lazy" }) : null),
    h("span.tx", h("b", c.title), asked ? h("span", asked) : null,
      h("span", status, extra ? ` · ${extra}` : "", ` · asked ${ago(c.requested_at)}`)),
    icon("right"));
}

export default async function render(root, { query }) {
  let mine = query.get("all") !== "1";
  const seg = h("div.seg");
  const body = h("div", h("div.loadmore", h("div.spin")));
  root.append(h("header.back-head", h("button.iconbtn", { onclick: () => back("/profile"), "aria-label": "Back" }, icon("left")), h("h1", "Requests")), seg, body);
  const paintSeg = () => swap(seg, ...[[true, "Yours"], [false, "Everyone's"]].map(([m, label]) =>
    h("button" + (m === mine ? ".on" : ""), { onclick: () => { if (m !== mine) { mine = m; pages = 1; setQuery({ all: mine ? null : "1" }); paintSeg(); load(); } } }, label)));
  // 40 a page, newest first; "Show more" goes on to the last one, and
  // requests that can't be shown as a title (no TMDB id) are counted.
  let pages = 1;
  const load = async () => {
    try {
      const got = [];
      let res = null;
      for (let p = 1; p <= pages; p++) {
        res = await get(`/api/v1/requests?page=${p}${mine ? "&mine=true" : ""}`, { fresh: true });
        got.push(res);
        if (!res.more) break;
      }
      const items = got.flatMap((r) => r.items);
      const hidden = got.reduce((n, r) => n + (r.not_shown || 0), 0);
      const more = res && res.more ? h("button.btn.btn-quiet", { onclick: () => { pages += 1; load(); } }, "Show more") : null;
      swap(body, items.length
        ? [h("div.rows", items.map(requestRow)),
          h("p.soft.row-note", `${items.length.toLocaleString()} of ${(res.total || items.length).toLocaleString()} requests shown`
            + (hidden ? ` · ${hidden} can't be shown here (TMDB doesn't know them)` : "")),
          more]
        : h("div.empty", h("b", "No requests yet"), "Tap Request on anything that isn't in the library."));
    } catch (e) { swap(body, h("div.err-box", e.message)); }
  };
  paintSeg();
  await load();
  let timer = null;
  const tick = () => { clearInterval(timer); timer = setInterval(() => { if (!document.hidden) load(); }, 15000); };
  tick();
  return { onShow: () => { load(); tick(); }, onHide: () => clearInterval(timer) };
}
