// Subtitles: your subtitle language and when subtitles show by themselves.
// Every player of Movie Night's starts a play with them (the website's,
// the phone app's and the TV's: internal/playback/subpick.go), and
// Download subtitles searches in the language first.
import { get, put } from "../api.js";
import { back } from "../nav.js";
import { sheet, toast } from "../ui.js";
import { h, icon, swap } from "../util.js";

const LANGS = [["eng", "English"], ["spa", "Spanish"], ["fre", "French"], ["ger", "German"], ["por", "Portuguese"], ["ita", "Italian"],
  ["dut", "Dutch"], ["swe", "Swedish"], ["dan", "Danish"], ["nor", "Norwegian"], ["fin", "Finnish"], ["pol", "Polish"],
  ["tur", "Turkish"], ["gre", "Greek"], ["ara", "Arabic"], ["heb", "Hebrew"], ["hin", "Hindi"], ["jpn", "Japanese"],
  ["kor", "Korean"], ["chi", "Chinese"]];
// When subtitles show, as Kodi's setting has it.
const MODES = [["off", "Off"], ["foreign", "Forced and foreign audio"], ["always", "Always"]];

export default async function render(root) {
  const body = h("div", h("div.loadmore", h("div.spin")));
  root.append(h("header.back-head", h("button.iconbtn", { onclick: () => back("/profile"), "aria-label": "Back" }, icon("left")), h("h1", "Subtitles")), body);
  let data;
  try { data = await get("/api/v1/me/subtitles", { fresh: true }); }
  catch (e) { swap(body, h("div.err-box", e.message)); return; }

  // One setting at a time; the answer is the settings as saved.
  async function save(patch) {
    try { data = await put("/api/v1/me/subtitles", patch); paint(); }
    catch (e) { toast(e.message, { error: true }); }
  }

  function pickFrom(title, options, current, key) {
    sheet((close) => h("div", h("h2", title),
      options.map(([code, label]) => h("button.opt", { onclick: async () => { close(); await save({ [key]: code }); } },
        h("span.grow", label), h("span.check" + (current === code ? ".on" : ""), current === code ? icon("check") : null)))));
  }

  function paint() {
    const lang = data.subtitle_language || "";
    const langName = (LANGS.find(([c]) => c === lang) || [null, lang])[1];
    const modeName = (MODES.find(([c]) => c === data.subtitle_mode) || [null, data.subtitle_mode])[1];
    swap(body,
      h("div.rows",
        h("button.trow", { onclick: () => pickFrom("Subtitle language", LANGS, lang, "subtitle_language") },
          h("span.ic", icon("subtitles")), h("span.tx", h("b", "Subtitle language"), h("span", langName || "None")), icon("right")),
        h("button.trow", { onclick: () => pickFrom("Show subtitles", MODES, data.subtitle_mode, "subtitle_mode") },
          h("span.ic", icon("eye")), h("span.tx", h("b", "Show subtitles"), h("span", modeName)), icon("right"))));
  }

  paint();
}
