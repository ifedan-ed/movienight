// Up next's next episodes in the browser: a show in no library gets a card
// for its next episode, marked new, with Request in place of Play; Request
// asks Sonarr for that episode's season only and the card says what came
// of it; the card itself opens the episode. A show in Jellyfin's
// library plays its next episode, named; unticking the episode before it
// moves the card back within one changes run of the worker's job (every
// two seconds here), and ticking it again moves it on. A desktop
// (Chromium, 1280 wide) and an iPhone (WebKit, 390 wide), against the person e2e_serve_test.go
// seeds with E2E_UPNEXT=1 (seedUpNext). Run with E2E_SUITE=upnext e2e/run.sh.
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
    if (SHOTS && current) await current.screenshot({ path: `${SHOTS}/fail-upnext-${failures}.png` }).catch(() => {});
  }
}

function expect(cond, message) {
  if (!cond) throw new Error(message);
}

const shot = async (page, file) => {
  if (SHOTS) await page.screenshot({ path: `${SHOTS}/${file}.png` });
};

async function run(name, browserType, device) {
  console.log(`${name}:`);
  const browser = await browserType.launch();
  const ctx = await browser.newContext({ ...device, timezoneId: "Europe/Berlin", extraHTTPHeaders: { "X-Dev-User": "e2e-upnext" } });
  const page = await ctx.newPage();
  current = page;
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const upNext = page.locator("section.row", { has: page.locator("h2.row-title", { hasText: "Up next" }) });
  const waiting = upNext.locator(".lcard.lwait[data-key='tv:1404']");

  await step("a show in no library has its new episode in Up next, with Request instead of Play", async () => {
    await page.goto(`${BASE}/?tab=shows`, { waitUntil: "networkidle" });
    await waiting.waitFor({ timeout: 15000 });
    // The row mid-screen: on a phone the tab bar floats over the bottom.
    await waiting.evaluate((el) => el.scrollIntoView({ block: "center" }));
    expect((await waiting.locator(".lt span").innerText()) === "S1 · E2 – Episode 2", "the card doesn't name the episode");
    expect(await waiting.locator(".lnew").innerText() === "New", "no New mark");
    expect(await waiting.locator(".play").count() === 0, "a play button on an episode nobody has");
    expect(await waiting.locator(".btn-request", { hasText: "Request" }).count() === 1, "no Request button");
    // The newest activity first: the new episode's day is newer than the
    // other show's watch five days ago.
    const keys = await upNext.locator("[data-key]").evaluateAll((els) => els.map((e) => e.dataset.key));
    expect(keys[0] === "tv:1404", `the order is ${keys}`);
    await page.waitForTimeout(400);
    await shot(page, `${name}-upnext`);
  });

  await step("a show in Jellyfin's library plays its next episode, named", async () => {
    const card = upNext.locator("a.lcard[data-key='tv:1399']");
    expect((await card.locator(".lt span").innerText()) === "S1 · E4 – Episode 4", "the playable card has no episode name");
    expect(await card.locator(".play").count() === 1, "no play button on an episode in the library");
  });

  await step("unticking the last episode watched moves the card back, ticking it moves it on", async () => {
    const card = upNext.locator("a.lcard[data-key='tv:1399']");
    // Home again until the worker's next run has the card on `want` (each
    // visit reads Up next afresh). Right after a tick the card is missing
    // for a moment: the kept episode is the one just watched, which Home
    // leaves out until the worker moves on.
    const until = async (want) => {
      for (let i = 0; i < 15; i++) {
        await page.goto(`${BASE}/?tab=shows`, { waitUntil: "networkidle" });
        if ((await card.count()) === 1 && (await card.locator(".lt span").innerText()) === want) return;
        await page.waitForTimeout(1000);
      }
      throw new Error(`the card never showed ${want}`);
    };
    // Unticked on the season page, waiting for the save (Chromium cancels a
    // request still under way when the page is left).
    await page.goto(`${BASE}/title/tv/1399/season/1`, { waitUntil: "networkidle" });
    await Promise.all([
      page.waitForResponse((r) => r.url().endsWith("/api/v1/title/tv/1399/episodes") && r.request().method() === "POST" && r.ok(), { timeout: 5000 }),
      page.locator(".ep#e3 .tick.on").click(),
    ]);
    await until("S1 · E3 – Episode 3");
    expect(await card.locator(".play").count() === 1, "the moved-back episode doesn't play");
    await card.evaluate((el) => el.scrollIntoView({ block: "center", inline: "center" }));
    await page.waitForTimeout(400);
    await shot(page, `${name}-upnext-unticked`);
    // Ticked again as watched five days ago, as seeded, so the next run
    // (and the next browser) starts from the same Up next.
    const fiveDaysAgo = new Date(Date.now() - 5 * 24 * 3600 * 1000).toISOString();
    const r = await page.request.post(`${BASE}/api/v1/title/tv/1399/episodes`,
      { data: { episodes: [{ season: 1, episode: 3 }], watched_at: fiveDaysAgo }, headers: { "X-Requested-With": "movienight" } });
    expect(r.ok(), `ticking again: ${r.status()}`);
    await until("S1 · E4 – Episode 4");
  });

  await step("Request asks for that season only and the card says what came of it", async () => {
    const [req] = await Promise.all([
      page.waitForRequest((r) => r.url().endsWith("/api/v1/title/tv/1404/request") && r.method() === "POST"),
      waiting.locator(".btn-request").click(),
    ]);
    expect(JSON.stringify(req.postDataJSON()) === JSON.stringify({ seasons: [1] }), `asked for ${req.postData()}`);
    // This suite runs in DRY_RUN: the answer is "not sent".
    await waiting.locator(".btn-status").waitFor({ timeout: 5000 });
    expect(page.url().endsWith("/?tab=shows"), "Request opened the episode as well");
    await page.waitForTimeout(400);
    await shot(page, `${name}-upnext-requested`);
  });

  await step("the card opens the episode", async () => {
    await Promise.all([page.waitForURL(/\/title\/tv\/1404\/season\/1\?episode=2/), waiting.locator(".lposter").click()]);
  });

  await step("no horizontal scroll and no script errors", async () => {
    await page.goto(`${BASE}/?tab=shows`, { waitUntil: "networkidle" });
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
