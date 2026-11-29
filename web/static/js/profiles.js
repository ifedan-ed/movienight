// "Who's watching?": the profile picker after sign-in, its PIN pad, and
// what the rest of the website needs to know about the profile in use (a
// kid's profile hides settings and Request).
//
// The active profile is kept by the server with this browser's sign-in
// (POST /api/v1/profiles/{id}/select), so nothing here is trusted for
// anything: the picker only asks. After a switch the page loads afresh,
// because every page and cached answer belongs to the profile it was made
// for.
import { get, post } from "./api.js";
import { avatar } from "./avatars.js";
import { h, icon, swap } from "./util.js";

// The account's profiles (GET /api/v1/profiles), read once per page load.
let family = null;

// Picked in this tab already: the picker shows once per visit, as on a TV.
const PICKED = "mn-profile-picked";

function picked() {
  try { return sessionStorage.getItem(PICKED) === "1"; } catch { return true; /* no storage: never nag */ }
}

function markPicked() {
  try { sessionStorage.setItem(PICKED, "1"); } catch { /* the picker shows again next load */ }
}

// boot reads the profiles before the first page draws (pages ask isKid),
// and shows the picker when the account has more than one and none was
// picked in this tab yet.
export async function boot() {
  try { family = await get("/api/v1/profiles", { fresh: true }); } catch { family = null; return; }
  const me = current();
  document.documentElement.classList.toggle("kid", !!me?.kid);
  if (family.items.length > 1 && !picked()) showPicker();
}

// current is the profile in use, or null before boot (or when it failed).
export function current() {
  return family ? family.items.find((p) => p.id === family.active) || null : null;
}

export function isKid() { return !!current()?.kid; }

// canRequest: false on a kid's profile whose requests are off.
export function canRequest() {
  const me = current();
  return !me || !me.kid || me.requests === "approval";
}

export function profileCount() { return family ? family.items.length : 1; }
export function canManage() { return !!family?.can_manage; }

// The Profile tab shows the profile in use instead of the plain icon, once
// there is more than one (called once the router has drawn the tab bar).
export function decorateTab() {
  const me = current();
  const tab = document.querySelector('#tabbar a[data-tab="profile"]');
  if (!me || profileCount() < 2 || !tab) return;
  const old = tab.querySelector("svg.i, .pav");
  if (old) old.replaceWith(avatar(me, "avatar-tab"));
}

// switchTo asks the server to put this browser on p; the page loads afresh
// on success (the same profile: just closes).
async function switchTo(p, pin = "") {
  await post(`/api/v1/profiles/${p.id}/select`, { pin });
  markPicked();
  if (p.id === family.active) return false;
  location.assign("/");
  return true;
}

// showPicker covers the page with the picker. closable: opened from
// Profile (an X goes back); after sign-in it must be answered.
export function showPicker({ closable = false } = {}) {
  if (!family || document.getElementById("picker")) return;
  const box = h("div.picker-in");
  const el = h("div.picker", { id: "picker", role: "dialog", "aria-modal": "true", "aria-label": "Who's watching?" }, box);
  // The keys go to whichever view is up (the tiles or the PIN pad).
  let onKey = () => {};
  const keys = (e) => onKey(e);
  const close = () => {
    el.classList.remove("open");
    document.removeEventListener("keydown", keys);
    setTimeout(() => el.remove(), 220);
    document.body.classList.remove("has-picker");
  };

  function tiles() {
    onKey = (e) => { if (e.key === "Escape" && closable) close(); };
    const grid = h("div.picker-grid", family.items.map((p) => h("button.ptile", {
      type: "button", "aria-label": p.pin ? `${p.name}, PIN` : p.name, dataset: { id: p.id },
      onclick: () => choose(p),
    }, avatar(p, "avatar-xl"), h("span.pname", p.name), p.pin ? h("span.plock", icon("lock")) : null)));
    swap(box,
      closable ? h("button.iconbtn.picker-x", { type: "button", "aria-label": "Close", onclick: close }, icon("x")) : null,
      h("h1", "Who's watching?"),
      grid,
      family.can_manage ? h("a.btn.btn-ghost.picker-manage", { href: "/settings/profiles", onclick: () => { markPicked(); close(); } },
        icon("edit"), "Manage profiles") : null);
    // On a TV-like keyboard, the profile in use takes the focus first.
    requestAnimationFrame(() => (grid.querySelector(`[data-id="${family.active}"]`) || grid.firstChild)?.focus({ preventScroll: true }));
  }

  async function choose(p) {
    if (p.pin && p.id !== family.active) return pinPad(p);
    try {
      if (!(await switchTo(p))) close();
    } catch (e) {
      tiles();
      showError(e.message);
    }
  }

  function showError(msg) {
    box.querySelector(".picker-err")?.remove();
    box.append(h("p.picker-err", { role: "alert" }, msg));
  }

  // The PIN pad: four dots, digits on screen and from the keyboard, sent
  // as soon as the fourth is in.
  function pinPad(p) {
    let digits = "";
    let busy = false;
    const dots = h("div.pin-dots", [0, 1, 2, 3].map(() => h("i")));
    const err = h("p.pin-err", { role: "alert" });
    const paint = () => dots.querySelectorAll("i").forEach((d, i) => d.classList.toggle("on", i < digits.length));
    const press = async (k) => {
      if (busy) return;
      if (k === "back") digits = digits.slice(0, -1);
      else if (digits.length < 4) digits += k;
      err.textContent = "";
      paint();
      if (digits.length < 4) return;
      busy = true;
      try {
        await switchTo(p, digits);
        close();
      } catch (e) {
        busy = false;
        digits = "";
        paint();
        err.textContent = e.message;
        dots.classList.remove("shake");
        void dots.offsetWidth; // restart the animation
        dots.classList.add("shake");
      }
    };
    const key = (k, label) => h("button.pin-key" + (k === "back" ? ".fn" : ""), {
      type: "button", "aria-label": k === "back" ? "Delete" : k, onclick: () => press(k),
    }, label);
    const pad = h("div.pin-keys",
      ["1", "2", "3", "4", "5", "6", "7", "8", "9"].map((d) => key(d, d)),
      h("span"), key("0", "0"), key("back", icon("backspace")));
    onKey = (e) => {
      if (/^[0-9]$/.test(e.key)) { e.preventDefault(); press(e.key); } else if (e.key === "Backspace") { e.preventDefault(); press("back"); } else if (e.key === "Escape") tiles();
    };
    swap(box,
      h("button.iconbtn.picker-x.left", { type: "button", "aria-label": "Back", onclick: tiles }, icon("left")),
      h("div.pin-who", avatar(p, "avatar-lg"), h("span.pname", p.name)),
      h("h2.pin-title", "Enter PIN"),
      dots, err, pad);
    requestAnimationFrame(() => pad.querySelector(".pin-key")?.focus({ preventScroll: true }));
  }

  tiles();
  document.addEventListener("keydown", keys);
  document.body.append(el);
  document.body.classList.add("has-picker");
  requestAnimationFrame(() => el.classList.add("open"));
}
