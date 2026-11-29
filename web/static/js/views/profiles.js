// Profiles: the account's profiles (add, rename, look, kid's age limit and
// requests, PIN, delete) and kids' requests waiting for a grown-up. Only
// from a grown-up's profile: the server refuses the rest, and a kid never
// sees the way here.
import { del, get, patch, post, put } from "../api.js";
import { avatar, swatch } from "../avatars.js";
import { back } from "../nav.js";
import { current, showPicker } from "../profiles.js";
import { confirmSheet, sheet, toast } from "../ui.js";
import { ago, h, icon, img, swap } from "../util.js";
import { askedLabel } from "./requests.js";

// The kids' age limits as the seg shows them (the server's age_limits).
const AGE_LABEL = { 0: "All ages", 7: "7+", 10: "10+", 13: "13+", 16: "16+" };

function subLine(p) {
  const parts = [];
  if (p.owner) parts.push("Account");
  if (p.kid) parts.push(p.max_age === 0 ? "Kid · all ages" : `Kid · up to ${p.max_age}`);
  if (p.active) parts.push("In use");
  return parts.join(" · ") || "Profile";
}

export default async function render(root) {
  const body = h("div", h("div.loadmore", h("div.spin")));
  root.append(h("header.back-head",
    h("button.iconbtn", { onclick: () => back("/profile"), "aria-label": "Back" }, icon("left")),
    h("h1", "Profiles")), body);

  let fam, waiting;
  async function load() {
    try {
      [fam, waiting] = await Promise.all([
        get("/api/v1/profiles", { fresh: true }),
        get("/api/v1/approvals", { fresh: true }).catch(() => ({ items: [] })),
      ]);
    } catch (e) { swap(body, h("div.err-box", e.message)); return; }
    if (!fam.can_manage) { swap(body, h("div.err-box", "Profiles are managed from a grown-up's profile.")); return; }
    paint();
  }

  function paint() {
    const rows = fam.items.map((p) => h("button.trow.prow", { type: "button", onclick: () => editor(p) },
      avatar(p, "avatar-md"),
      h("span.tx", h("b", p.name), h("span", subLine(p))),
      p.pin ? h("span.plock", { title: "PIN" }, icon("lock")) : null,
      icon("right")));
    swap(body,
      h("div.rows", rows),
      h("div.pbtns",
        h("button.btn.btn-request", { type: "button", onclick: () => editor(null) }, icon("plus"), "Add profile"),
        fam.items.length > 1 ? h("button.btn.btn-ghost", { type: "button", onclick: () => showPicker({ closable: true }) }, icon("swap"), "Switch profile") : null),
      waiting.items.length ? h("section.row",
        h("div.row-head", h("div.row-titles", h("h2.row-title", "Requests to approve"))),
        h("div.rows", waiting.items.map(approvalRow))) : null);
  }

  function approvalRow(a) {
    const c = a.card;
    const answer = async (approve, btn) => {
      btn.disabled = true;
      try {
        const r = await post(`/api/v1/approvals/${a.id}`, { approve });
        toast(!approve ? "Declined" : r.dry_run ? "Test mode: request not sent" : r.already ? "Already requested" : `Requested ${c ? c.title : ""}`.trim());
        await load();
      } catch (e) { btn.disabled = false; toast(e.message, { error: true }); }
    };
    const yes = h("button.btn.btn-small.btn-request", { type: "button", onclick: () => answer(true, yes) }, "Approve");
    const no = h("button.btn.btn-small.btn-quiet", { type: "button", onclick: () => answer(false, no) }, "Decline");
    return h("div.trow.approval",
      c ? h("a.thumb", { href: `/title/${c.media_type}/${c.tmdb_id}` }, c.poster ? h("img", { src: img(c.poster, "w154"), alt: "", loading: "lazy" }) : null) : h("span.thumb"),
      h("span.tx", h("b", c ? c.title : "A title TMDB no longer has"),
        h("span", [a.profile_name, askedLabel(a.seasons, a.episodes), ago(a.created_at)].filter(Boolean).join(" · "))),
      h("span.ap-acts", yes, no));
  }

  // editor is the add (p null) and change sheet.
  function editor(p) {
    const draft = p ? { ...p } : { name: "", avatar: fam.avatars[1] || "", colour: fam.colours[fam.items.length % fam.colours.length], kid: false, max_age: 10, requests: "off" };
    if (draft.max_age == null) draft.max_age = 10;
    sheet((close) => {
      const wrap = h("div.pedit");
      const preview = h("div.pedit-preview");
      const name = h("input.input", { value: draft.name, placeholder: "Name", maxlength: 40, "aria-label": "Name", autocomplete: "off" });
      name.addEventListener("input", () => { draft.name = name.value; drawPreview(); });
      const drawPreview = () => swap(preview, avatar({ ...draft, name: draft.name || "?" }, "avatar-lg"));

      const faces = h("div.pick-faces");
      const drawFaces = () => swap(faces, fam.avatars.map((a) => h("button.pick-face" + (a === draft.avatar ? ".on" : ""), {
        type: "button", "aria-label": a || "Letter", "aria-pressed": String(a === draft.avatar),
        onclick: () => { draft.avatar = a; drawFaces(); drawPreview(); },
      }, avatar({ name: draft.name || "A", avatar: a, colour: draft.colour }, "avatar-sm"))));
      const colours = h("div.pick-colours");
      const drawColours = () => swap(colours, fam.colours.map((c) => h("button.pick-colour" + (c === draft.colour ? ".on" : ""), {
        type: "button", "aria-label": c, "aria-pressed": String(c === draft.colour), style: { background: swatch(c) },
        onclick: () => { draft.colour = c; drawColours(); drawFaces(); drawPreview(); },
      })));

      const kidBox = h("div");
      const seg = (values, label, value, set) => h("div.seg.pseg", values.map((v) => h("button" + (v === value ? ".on" : ""), {
        type: "button", onclick: () => { set(v); drawKid(); },
      }, label(v))));
      const drawKid = () => swap(kidBox,
        p && p.owner ? null : h("div.setrow.kidrow",
          h("span.tx", h("b", "Kid")),
          h("button.switch" + (draft.kid ? ".on" : ""), { type: "button", role: "switch", "aria-checked": String(draft.kid), "aria-label": "Kid",
            onclick: () => { draft.kid = !draft.kid; drawKid(); } })),
        draft.kid ? h("div.field", h("label", "Age limit"), seg(fam.age_limits, (v) => AGE_LABEL[v] ?? `${v}+`, draft.max_age, (v) => { draft.max_age = v; })) : null,
        draft.kid ? h("div.field", h("label", "Requests"), seg(["off", "approval"], (v) => (v === "off" ? "Off" : "Ask a grown-up"), draft.requests, (v) => { draft.requests = v; })) : null);

      const save = h("button.btn.btn-request", { type: "button" }, p ? "Save" : "Add profile");
      save.addEventListener("click", async () => {
        if (!draft.name.trim()) { name.focus(); return; }
        save.disabled = true;
        const bodyOut = { name: draft.name.trim(), avatar: draft.avatar, colour: draft.colour, kid: draft.kid, max_age: draft.max_age, requests: draft.requests };
        try {
          if (p) await patch(`/api/v1/profiles/${p.id}`, bodyOut);
          else await post("/api/v1/profiles", bodyOut);
          close();
          toast(p ? "Saved" : `Added ${bodyOut.name}`);
          // The profile in use changed its look: the tab bar's avatar too.
          if (p && p.id === current()?.id) location.reload(); else load();
        } catch (e) { save.disabled = false; toast(e.message, { error: true }); }
      });

      const extra = p ? h("div.pedit-more",
        h("button.btn.btn-ghost", { type: "button", onclick: () => { close(); pinSheet(p); } }, icon("lock"), p.pin ? "Change PIN" : "Set a PIN"),
        p.pin ? h("button.btn.btn-quiet", { type: "button", onclick: async () => {
          try { await del(`/api/v1/profiles/${p.id}/pin`); close(); toast("PIN removed"); load(); } catch (e) { toast(e.message, { error: true }); }
        } }, "Remove PIN") : null,
        !p.owner && !p.active ? h("button.btn.btn-quiet.danger-text", { type: "button", onclick: () => {
          close();
          confirmSheet(`Delete ${p.name}?`, "Their history, ratings, watchlist, lists and settings go too.", "Delete profile", async () => {
            try { await del(`/api/v1/profiles/${p.id}`); toast(`Deleted ${p.name}`); load(); } catch (e) { toast(e.message, { error: true }); }
          });
        } }, icon("trash"), "Delete profile") : null) : null;

      drawPreview(); drawFaces(); drawColours(); drawKid();
      swap(wrap,
        h("h2", p ? p.name : "Add profile"),
        preview,
        h("div.field", name),
        h("div.field", h("label", "Avatar"), faces),
        h("div.field", h("label", "Colour"), colours),
        kidBox,
        save,
        extra);
      if (!p) setTimeout(() => name.focus(), 260);
      return wrap;
    });
  }

  // pinSheet sets a profile's 4-digit PIN.
  function pinSheet(p) {
    sheet((close) => {
      const input = h("input.input.pin-input", { type: "password", inputmode: "numeric", pattern: "[0-9]*", maxlength: 4,
        autocomplete: "new-password", "aria-label": "New PIN", placeholder: "••••" });
      const submit = async () => {
        const pin = input.value.trim();
        if (!/^[0-9]{4}$/.test(pin)) { toast("A PIN is 4 digits", { error: true }); input.focus(); return; }
        try { await put(`/api/v1/profiles/${p.id}/pin`, { pin }); close(); toast("PIN set"); load(); } catch (e) { toast(e.message, { error: true }); }
      };
      input.addEventListener("keydown", (e) => { if (e.key === "Enter") submit(); });
      setTimeout(() => input.focus(), 260);
      return h("div", h("h2", `PIN for ${p.name}`), h("div", { style: { height: "10px" } }),
        h("div.field", input), h("button.btn.btn-request", { type: "button", onclick: submit }, "Save PIN"));
    });
  }

  await load();
  return { onShow: load };
}
