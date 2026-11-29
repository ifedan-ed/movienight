// Profile avatars: a rounded tile in the profile's colour with one of a few
// drawn faces, or the name's first letter. The server keeps only the two
// names (users.avatar and users.colour, internal/profiles lists them); the
// drawings live here, so the phone and TV apps draw their own to match.

// Each colour is a two-stop gradient, dark enough for white drawings.
const COLOURS = {
  red: ["#f2555a", "#b4232c"],
  orange: ["#ff8a3d", "#c94f0c"],
  amber: ["#f7c04a", "#d28a07"],
  green: ["#3cc982", "#16834c"],
  teal: ["#27c2b0", "#0b7a6e"],
  blue: ["#5b82f0", "#2846b5"],
  violet: ["#a46ee0", "#6a2ea3"],
  pink: ["#f2609c", "#b51f66"],
};

// The faces, drawn on a 100×100 box: white shapes, with a dark ink for the
// eyes and details so they read on every colour.
const INK = "rgba(20, 14, 30, .82)";
const FACES = {
  smile: `<circle cx="34" cy="40" r="7" fill="#fff"/><circle cx="66" cy="40" r="7" fill="#fff"/>
    <path d="M27 60c6 12 40 12 46 0" stroke="#fff" stroke-width="7" stroke-linecap="round" fill="none"/>`,
  cat: `<path d="M22 30 30 10l16 16h8l16-16 8 20v26c0 18-14 30-28 30S22 74 22 56z" fill="#fff"/>
    <circle cx="39" cy="50" r="5" fill="${INK}"/><circle cx="61" cy="50" r="5" fill="${INK}"/>
    <path d="M45 61h10l-5 6z" fill="#f48aa8"/>
    <path d="M50 67v4M38 64H24M38 69l-13 5M62 64h14M62 69l13 5" stroke="${INK}" stroke-width="2.6" stroke-linecap="round"/>`,
  bear: `<circle cx="27" cy="27" r="12" fill="#fff"/><circle cx="73" cy="27" r="12" fill="#fff"/>
    <circle cx="27" cy="27" r="5" fill="${INK}" opacity=".35"/><circle cx="73" cy="27" r="5" fill="${INK}" opacity=".35"/>
    <circle cx="50" cy="54" r="32" fill="#fff"/><circle cx="39" cy="47" r="4.6" fill="${INK}"/><circle cx="61" cy="47" r="4.6" fill="${INK}"/>
    <ellipse cx="50" cy="64" rx="12" ry="9" fill="${INK}" opacity=".18"/><path d="M45 60h10l-5 5z" fill="${INK}"/>`,
  fox: `<path d="M16 18 40 36h20l24-18-4 34L50 88 20 52z" fill="#fff"/>
    <path d="M20 52 50 88l30-36-12 2-18 12-18-12z" fill="${INK}" opacity=".12"/>
    <circle cx="38" cy="52" r="4.6" fill="${INK}"/><circle cx="62" cy="52" r="4.6" fill="${INK}"/>
    <path d="M45 70h10l-5 6z" fill="${INK}"/>`,
  robot: `<path d="M50 12v10" stroke="#fff" stroke-width="5" stroke-linecap="round"/><circle cx="50" cy="11" r="5" fill="#fff"/>
    <rect x="20" y="24" width="60" height="54" rx="14" fill="#fff"/>
    <rect x="31" y="40" width="13" height="13" rx="3.5" fill="${INK}"/><rect x="56" y="40" width="13" height="13" rx="3.5" fill="${INK}"/>
    <path d="M36 65h28" stroke="${INK}" stroke-width="5" stroke-linecap="round"/>
    <rect x="12" y="42" width="8" height="18" rx="3" fill="#fff"/><rect x="80" y="42" width="8" height="18" rx="3" fill="#fff"/>`,
  rocket: `<path d="M50 10c16 10 22 30 18 52H32C28 40 34 20 50 10z" fill="#fff"/>
    <circle cx="50" cy="38" r="8" fill="${INK}" opacity=".75"/>
    <path d="M32 50 20 66l14-2zM68 50l12 16-14-2z" fill="#fff"/>
    <path d="M40 68c2 10 6 16 10 20 4-4 8-10 10-20z" fill="#ffd36b"/>`,
  star: `<path d="m50 10 11.8 24 26.4 3.8-19.1 18.6 4.5 26.3L50 70.3 26.4 82.7l4.5-26.3L11.8 37.8 38.2 34z" fill="#fff"/>
    <circle cx="42" cy="46" r="4" fill="${INK}"/><circle cx="58" cy="46" r="4" fill="${INK}"/>
    <path d="M43 56c3 4 11 4 14 0" stroke="${INK}" stroke-width="3.4" stroke-linecap="round" fill="none"/>`,
  ghost: `<path d="M22 86V46a28 28 0 0 1 56 0v40l-9.3-8-9.4 8-9.3-8-9.3 8-9.4-8z" fill="#fff"/>
    <ellipse cx="40" cy="46" rx="5" ry="7" fill="${INK}"/><ellipse cx="60" cy="46" rx="5" ry="7" fill="${INK}"/>
    <ellipse cx="50" cy="62" rx="5" ry="4" fill="${INK}" opacity=".8"/>`,
};

// The first letter of a name, as it should show on a tile.
function letter(name) {
  const ch = [...(name || "").trim()][0] || "?";
  return ch.toLocaleUpperCase();
}

// avatar draws a profile ({name, avatar, colour}); cls adds a size class
// (avatar-xl on the picker, avatar-sm in rows and the tab bar).
export function avatar(p, cls = "") {
  const [a, b] = COLOURS[p.colour] || COLOURS.amber;
  const el = document.createElement("span");
  el.className = `pav ${cls}`.trim();
  el.style.background = `linear-gradient(150deg, ${a}, ${b})`;
  el.setAttribute("aria-hidden", "true");
  const face = FACES[p.avatar];
  if (face) {
    el.innerHTML = `<svg viewBox="0 0 100 100" fill="none">${face}</svg>`;
  } else {
    el.classList.add("letter");
    el.textContent = letter(p.name);
  }
  return el;
}

// A colour's gradient, for the swatches on the manage page.
export function swatch(colour) {
  const [a, b] = COLOURS[colour] || COLOURS.amber;
  return `linear-gradient(150deg, ${a}, ${b})`;
}
