// Play: the title in Movie Night's own player (views/watch.js), at once.
// The play info says whether the title plays at all and, for a show, which
// episode (the next one when none is named); the watch page does the rest.
// No list of subtitles before playing: the server chooses one as Kodi does
// (the person's language and subtitle mode, or what they picked for the
// title before; internal/playback/subpick.go).
import { get } from "./api.js";
import { go } from "./nav.js";
import { toast } from "./ui.js";

export async function playTitle(c, { season = null, episode = null } = {}) {
  const qs = season != null && episode != null ? `?season=${season}&episode=${episode}` : "";
  let info;
  try { info = await get(`/api/v1/title/${c.media_type}/${c.tmdb_id}/play${qs}`, { fresh: true }); }
  catch (e) { toast(e.message, { error: true }); return; }
  if (!info.available) {
    toast(c.media_type === "tv" ? "That episode isn't in the library yet" : "This isn't in the library yet");
    return;
  }
  const sn = info.season ?? season, en = info.episode ?? episode;
  go(`/watch/${c.media_type}/${c.tmdb_id}` + (sn != null && en != null ? `?season=${sn}&episode=${en}` : ""));
}
