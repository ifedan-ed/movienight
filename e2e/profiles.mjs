// Profiles in the browser: "Who's watching?" after sign-in, a kid's profile
// (its Home, a title above its limit, a request that asks a grown-up), the
// PIN pad on the way back to a grown-up's profile, and managing profiles.
// A desktop (Chromium, 1280 wide) and an iPhone (WebKit, 390 wide), against
// the account e2e_serve_test.go seeds with E2E_PROFILES=1: "family" (its own
// profile the owner, PIN 1234), Ada, and Mia, a kid up to 10. Run with
// E2E_SUITE=profiles e2e/run.sh.
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { webkit, chromium, devices } = require("playwright");
const BASE = process.argv[2] || "http://127.0.0.1:8139";
const SHOTS = process.env.E2E_SHOTS || "";

let failures = 0;
let current = null;

async function step(name, fn) {
  try {
    await fn();
    console.log(`  ok   ${name}`);
  } catch (e) {
    failures += 1;
    console.log(`  FAIL ${name}: ${e.message.split("\n")[0]}`);
    if (SHOTS && current) await current.screenshot({ path: `${SHOTS}/fail-profiles-${failures}.png` }).catch(() => {});
  }
}

function expect(cond, message) {
  if (!cond) throw new Error(message);
}

const shot = async (page, file, opts = {}) => {
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/${file}.png`, ...opts });
};

async function run(name, browserType, device) {
  console.log(`${name}:`);
  const browser = await browserType.launch();
  const ctx = await browser.newContext({ ...device, timezoneId: "Europe/Berlin" });
  const page = await ctx.newPage();
  current = page;
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const settle = () => page.waitForTimeout(450);

  await step("signing in shows Who's watching? with every profile", async () => {
    await page.goto(`${BASE}/signin`, { waitUntil: "networkidle" });
    await page.fill("#username", "family");
    await page.fill("#password", "family night 2026");
    await Promise.all([page.waitForNavigation({ waitUntil: "networkidle" }), page.click("button[type=submit]")]);
    await page.waitForSelector("#picker.open .ptile", { timeout: 10000 });
    const names = await page.locator("#picker .ptile .pname").allInnerTexts();
    expect(names.join(",") === "the owner,Ada,Mia", `the picker shows ${names}`);
    expect(await page.locator("#picker .ptile").nth(0).locator(".plock").count() === 1, "the owner's PIN lock isn't shown");
    await page.waitForSelector("#picker .picker-manage", { timeout: 3000 });
    await settle();
    await shot(page, `${name}-picker`);
  });

  await step("picking the kid opens a kid's Home with only titles for kids", async () => {
    await Promise.all([page.waitForNavigation({ waitUntil: "networkidle" }), page.locator("#picker .ptile", { hasText: "Mia" }).click()]);
    await page.waitForSelector("section.row .card", { timeout: 15000 });
    expect(await page.locator("#picker").count() === 0, "the picker came back after picking");
    expect(await page.evaluate(() => document.documentElement.classList.contains("kid")), "the page doesn't know it's a kid's");
    // The fake TMDB rates odd ids R or TV-MA: none may show.
    const ids = await page.locator("section.row a.card[data-key]").evaluateAll((els) =>
      els.map((a) => Number(a.dataset.key.split(":").pop())));
    expect(ids.length > 0 && ids.every((id) => id % 2 === 0), `cards on a kid's Home: ${ids.filter((id) => id % 2)}`);
    await settle();
    await shot(page, `${name}-kid-home`);
  });

  await step("a title above the kid's limit doesn't open, even by its address", async () => {
    await page.goto(`${BASE}/title/movie/603`, { waitUntil: "networkidle" });
    await page.waitForSelector(".err-box, .d-error, .empty", { timeout: 8000 });
    expect((await page.locator("body").innerText()).includes("Not available on this profile"), "no word that it's not for this profile");
  });

  await step("a kid's request asks a grown-up", async () => {
    await page.goto(`${BASE}/title/movie/122`, { waitUntil: "networkidle" });
    const req = page.locator(".btn-request", { hasText: "Request" });
    if (await req.count()) await req.first().click();
    await page.waitForSelector(".btn-status:has-text('Asked a grown-up')", { timeout: 8000 });
  });

  await step("a kid's Profile has no settings, and Switch profile asks the grown-up's PIN", async () => {
    await page.goto(`${BASE}/profile`, { waitUntil: "networkidle" });
    await page.waitForSelector("button.trow:has-text('Switch profile')", { timeout: 8000 });
    const text = await page.locator("#view").innerText();
    expect(!/Account|Subtitles|Home rows|Download my data/.test(text), "settings show on a kid's profile");
    await shot(page, `${name}-kid-profile`);
    await page.locator("button.trow", { hasText: "Switch profile" }).click();
    await page.waitForSelector("#picker.open .ptile", { timeout: 5000 });
    expect(await page.locator("#picker .picker-manage").count() === 0, "a kid's picker offers Manage profiles");
    await page.locator("#picker .ptile", { hasText: "the owner" }).click();
    await page.waitForSelector("#picker .pin-keys", { timeout: 5000 });
    await page.locator("#picker .pin-key", { hasText: "1" }).click();
    await page.locator("#picker .pin-key", { hasText: "2" }).click();
    await settle();
    await shot(page, `${name}-pin-pad`);
  });

  await step("a wrong PIN is refused; the right one opens the grown-up's profile", async () => {
    // Clear the two digits, then 9 9 9 9 from the keyboard.
    await page.locator("#picker .pin-key[aria-label='Delete']").click();
    await page.locator("#picker .pin-key[aria-label='Delete']").click();
    for (const k of "9999") await page.keyboard.press(k);
    await page.waitForSelector("#picker .pin-err:has-text('Wrong PIN')", { timeout: 5000 });
    await shot(page, `${name}-pin-wrong`);
    await Promise.all([page.waitForNavigation({ waitUntil: "networkidle" }), (async () => { for (const k of "1234") await page.keyboard.press(k); })()]);
    await page.goto(`${BASE}/profile`, { waitUntil: "networkidle" });
    await page.waitForSelector("header.head h1:has-text('the owner')", { timeout: 8000 });
    expect(!(await page.evaluate(() => document.documentElement.classList.contains("kid"))), "still a kid's page");
  });

  await step("Profiles lists the three, Mia's request waits for approval, and the editor opens", async () => {
    await page.locator("a.trow", { hasText: "Profiles" }).click();
    await page.waitForSelector(".prow", { timeout: 8000 });
    expect(await page.locator(".prow").count() === 3, "not three profiles");
    await page.waitForSelector(".approval:has-text('Mia')", { timeout: 5000 });
    await settle();
    await shot(page, `${name}-manage-profiles`, { fullPage: true });
    await page.locator(".prow", { hasText: "Mia" }).click();
    await page.waitForSelector(".sheet.open .pick-faces", { timeout: 5000 });
    expect(await page.locator(".sheet .seg button.on", { hasText: "10+" }).count() === 1, "Mia's limit isn't 10+");
    await page.waitForTimeout(400);
    await shot(page, `${name}-manage-edit`);
    await page.locator(".sheet-bg").click({ position: { x: 5, y: 5 } });
  });

  await step("Sign in a TV: the code from the TV's QR code is filled in, and Sign in signs the TV in", async () => {
    // The TV app's side, as it calls the server (no sign-in of its own).
    const tv = await ctx.request.post(`${BASE}/api/v1/app/pair`, { headers: { "X-Requested-With": "movienight" }, data: { device: "Living room TV" } });
    const start = await tv.json();
    expect(/^[A-Z2-9]{4}-[A-Z2-9]{4}$/.test(start.code || ""), `no code: ${JSON.stringify(start)}`);
    await page.goto(`${BASE}/link?code=${start.code.replace("-", "")}`, { waitUntil: "networkidle" });
    await page.waitForSelector("#link-code", { timeout: 8000 });
    expect(await page.inputValue("#link-code") === start.code, `the code shows as ${await page.inputValue("#link-code")}`);
    const before = await ctx.request.post(`${BASE}/api/v1/app/pair/poll`, { headers: { "X-Requested-With": "movienight" }, data: { poll: start.poll } });
    expect((await before.json()).status === "waiting", "opening the page signed the TV in by itself");
    await settle();
    await shot(page, `${name}-link`);
    await page.locator(".link-form button[type=submit]").click();
    await page.waitForSelector(".link-done:has-text('Living room TV')", { timeout: 8000 });
    expect(new URL(page.url()).search === "", "the used code stayed in the address");
    await shot(page, `${name}-link-done`);
    const after = await (await ctx.request.post(`${BASE}/api/v1/app/pair/poll`, { headers: { "X-Requested-With": "movienight" }, data: { poll: start.poll } })).json();
    expect(after.status === "ok" && /^mn_app_/.test(after.token) && after.user === "family", `the TV got ${JSON.stringify(after)}`);
  });

  await step("no horizontal scroll and no script errors", async () => {
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(wide <= 0, `the page is ${wide}px wider than the screen`);
    expect(errors.length === 0, errors.join(" | "));
  });
  await browser.close();
}

await run("desktop", chromium, { viewport: { width: 1280, height: 800 } });
await run("phone", webkit, devices["iPhone 13"]);
console.log(failures ? `${failures} FAILED` : "all passed");
process.exit(failures ? 1 : 0);
