// /link: sign in a TV with the code it shows, as Jellyfin's Quick Connect.
//
// The Movie Night TV app shows a code and a QR code to this page with the
// code in it (/link?code=ABCD2345). The code is never sent by opening the
// page: the person presses Sign in, so a QR code photographed off someone
// else's screen cannot sign a TV in to your account by itself. The same
// route takes a Kodi's code, so nobody has to know which kind of TV it is.
import { post } from "../api.js";
import { back } from "../nav.js";
import { toast } from "../ui.js";
import { h, icon, swap } from "../util.js";

// What the TV shows: 8 letters and digits, written ABCD-2345. People type it
// in any case and with or without the dash; the server reads it the same way.
function shown(code) {
  const c = (code || "").toUpperCase().replace(/[^A-Z0-9]/g, "").slice(0, 8);
  return c.length > 4 ? `${c.slice(0, 4)}-${c.slice(4)}` : c;
}

export default function render(root) {
  const body = h("div");
  root.append(h("header.back-head", h("button.iconbtn", { onclick: () => back("/profile"), "aria-label": "Back" }, icon("left")), h("h1", "Sign in a TV")), body);

  const codeInput = h("input.input.code-input", {
    type: "text", placeholder: "ABCD-2345", maxlength: 12, autocapitalize: "characters", autocomplete: "off", spellcheck: "false",
    inputmode: "text", enterkeyhint: "go", "aria-label": "Code shown on the TV",
    value: shown(new URLSearchParams(location.search).get("code")),
  });
  const button = h("button.btn.btn-request", { type: "submit" }, icon("tv"), "Sign in");

  async function go(e) {
    e.preventDefault();
    const code = codeInput.value.trim();
    if (!code) { codeInput.focus(); return; }
    button.disabled = true;
    try {
      const r = await post("/api/v1/me/devices/pair", { code });
      done(r.device);
    } catch (err) {
      toast(err.message, { error: true });
      button.disabled = false;
    }
  }

  function done(device) {
    // The code in the address is used up: leave it out of history.
    history.replaceState(history.state, "", "/link");
    swap(body, h("div.panel.link-done",
      h("div.big-ok", icon("tickFill")),
      h("h2", device),
      h("p.soft", "Signed in"),
      h("button.btn.btn-quiet", { onclick: () => back("/profile") }, "Done")));
  }

  swap(body, h("form.panel.link-form", { onsubmit: go },
    h("label.soft", { for: "link-code" }, "Code shown on the TV"),
    Object.assign(codeInput, { id: "link-code" }),
    button));
  // A code from the QR code is ready to confirm; otherwise type it.
  if (!codeInput.value) setTimeout(() => codeInput.focus(), 0);
}
