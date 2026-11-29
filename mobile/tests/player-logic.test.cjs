// The built-in player's rules (src/lib/player/logic.ts) and the parsing of
// mpv's track and chapter lists (modules/mpv-player/src/parse.ts). Node
// loads the TypeScript directly (type stripping); the files import nothing
// at run time. The native view itself can only be checked on a device.
const { test } = require('node:test');
const assert = require('node:assert/strict');

let logic, parse;
const load = async () => {
  logic ??= await import('../src/lib/player/logic.ts');
  parse ??= await import('../modules/mpv-player/src/parse.ts');
  return { logic, parse };
};

const abs = (p) => `https://mn.test${p}`;
const sub = (over) => ({ index: 3, label: 'English - SUBRIP', codec: 'subrip', default: false, kind: 'text', url: '/api/v1/stream/T/subtitles/3.vtt', ...over });
const mpvSub = (over) => ({ id: 1, type: 'sub', external: false, selected: false, default: false, forced: false, ...over });

test('caps name every container and codec the server knows', async () => {
  const { logic } = await load();
  // MKV as a file: mpv seeks in it by its own index (HLS of a copied MKV
  // lands off target where keyframes are far apart).
  assert.deepEqual(logic.CAPS.direct_containers, ['mp4', 'webm', 'mkv']);
  assert.equal(logic.CAPS.direct_video.length, 5);
  assert.equal(logic.CAPS.direct_audio.length, 10);
  assert.ok(logic.CAPS.direct_audio.includes('dts') && logic.CAPS.direct_audio.includes('truehd'));
  assert.deepEqual(logic.CAPS.hls_video, logic.CAPS.direct_video);
  // HLS segments never carry DTS or TrueHD, so they are not asked for there.
  assert.deepEqual(logic.CAPS.hls_audio, logic.CAPS.direct_audio.filter((a) => a !== 'dts' && a !== 'truehd'));
});

test('jumps add up from a seek still under way, within the film', async () => {
  const { logic } = await load();
  assert.equal(logic.jumpTarget(100, 600, null, 10), 110);
  assert.equal(logic.jumpTarget(100, 600, null, -10), 90);
  // A second press while mpv is still getting to 110 counts from 110.
  const pending = { target: 110, at: 0, started: true };
  assert.equal(logic.jumpTarget(100, 600, pending, 10), 120);
  assert.equal(logic.jumpTarget(3, 600, null, -10), 0);
  assert.equal(logic.jumpTarget(595, 600, null, 10), 599);
  assert.equal(logic.jumpTarget(50, 0, null, 10), 60); // length not known yet
});

test('a seek holds its target until mpv is there, or has landed elsewhere', async () => {
  const { logic } = await load();
  const p = (started) => ({ target: 600, at: 1000, started });
  // mpv still reports the old second: held.
  assert.equal(logic.seekSettled(p(false), 120, false, 1500), false);
  assert.equal(logic.seekSettled(p(true), 120, true, 1500), false);
  // Near the target: done.
  assert.equal(logic.seekSettled(p(false), 601.5, true, 1500), true);
  // mpv seeked and stopped somewhere else: its position is the truth.
  assert.equal(logic.seekSettled(p(true), 640, false, 1500), true);
  // Never held longer than SEEK_HOLD_MS.
  assert.equal(logic.seekSettled(p(false), 120, false, 1000 + logic.SEEK_HOLD_MS), true);
});

test('clock and labels read as on the website', async () => {
  const { logic } = await load();
  assert.equal(logic.clock(0), '0:00');
  assert.equal(logic.clock(65.9), '1:05');
  assert.equal(logic.clock(3725), '1:02:05');
  assert.equal(logic.signed(0.5), '+0.5 s');
  assert.equal(logic.signed(-1), '−1.0 s');
  assert.equal(logic.cleanLabel('English - SUBRIP'), 'English');
  assert.equal(logic.cleanLabel('Signs - ASS - Default'), 'Signs');
});

test('steps stay inside their list, starting from the nearest value', async () => {
  const { logic } = await load();
  assert.equal(logic.step(logic.SPEEDS, 1, 1), 1.25);
  assert.equal(logic.step(logic.SPEEDS, 2, 1), 2);
  assert.equal(logic.step(logic.SPEEDS, 0.5, -1), 0.5);
  assert.equal(logic.step(logic.SIZES, 1.2, 1), 1.3); // 1.2 is nearest 1.15
});

test('resume is asked only for a point worth going back to', async () => {
  const { logic } = await load();
  assert.equal(logic.shouldAskResume(10, 6000), false);
  assert.equal(logic.shouldAskResume(600, 6000), true);
  assert.equal(logic.shouldAskResume(5800, 6000), false);
  assert.equal(logic.shouldAskResume(600, 0), true);
});

test('segments, Skip and Next episode', async () => {
  const { logic } = await load();
  const intro = { kind: 'intro', start_s: 30, end_s: 90 };
  const credits = { kind: 'credits', start_s: 2500, end_s: 2600 };
  const segs = [intro, credits];
  assert.equal(logic.segmentAt(segs, 29), null);
  assert.equal(logic.segmentAt(segs, 30), intro);
  assert.equal(logic.segmentAt(segs, 89.5), null); // the last second hides the button
  assert.equal(logic.skipTarget(intro, { next: null }, 2600), 90);
  const next = { next: { season: 1, episode: 2, title: 'Two' } };
  assert.equal(logic.skipTarget(credits, next, 2600), 'next');
  assert.equal(logic.skipTarget(credits, { next: null }, 2600), 2600);
  assert.equal(logic.showNext(next, 100, 2600, false, null), false);
  assert.equal(logic.showNext(next, 2580, 2600, false, null), true);
  assert.equal(logic.showNext(next, 2500, 2600, false, credits), true);
  assert.equal(logic.showNext({ next: null }, 2590, 2600, true, null), false);
});

test('picture modes map to panscan, keepaspect and zoom', async () => {
  const { logic } = await load();
  assert.deepEqual(logic.pictureSettings('fit'), { panscan: 0, keepAspect: true, zoom: 1 });
  assert.deepEqual(logic.pictureSettings('fill'), { panscan: 1, keepAspect: true, zoom: 1 });
  assert.deepEqual(logic.pictureSettings('stretch'), { panscan: 0, keepAspect: false, zoom: 1 });
  assert.deepEqual(logic.pictureSettings('zoom-125'), { panscan: 0, keepAspect: true, zoom: 1.25 });
});

test('subtitles: mpv\'s own embedded track when the file plays, the proxy file otherwise', async () => {
  const { logic } = await load();
  const tracks = [mpvSub({ id: 1, ffIndex: 3 }), mpvSub({ id: 2, ffIndex: 4 })];
  assert.deepEqual(logic.planSubtitle(null, 'direct', tracks, abs), { do: 'off' });
  assert.deepEqual(logic.planSubtitle(sub(), 'direct', tracks, abs), { do: 'select', id: 1 });
  // HLS carries no subtitles: the proxy's file is added.
  assert.deepEqual(logic.planSubtitle(sub(), 'hls', tracks, abs),
    { do: 'add', url: 'https://mn.test/api/v1/stream/T/subtitles/3.vtt', title: 'English', lang: undefined });
  // Added once, then selected by its id.
  const added = [...tracks, mpvSub({ id: 5, external: true, externalFilename: 'https://mn.test/api/v1/stream/T/subtitles/3.vtt' })];
  assert.deepEqual(logic.planSubtitle(sub(), 'hls', added, abs), { do: 'select', id: 5 });
  // An external file (or a stored one) is always the proxy's.
  assert.equal(logic.planSubtitle(sub({ external: true, index: 9, url: '/s/9.vtt' }), 'direct', tracks, abs).do, 'add');
  // A picture subtitle: mpv draws it from the file; in HLS it is burnt in.
  const pgs = sub({ index: 4, kind: 'image', url: null, codec: 'PGSSUB' });
  assert.deepEqual(logic.planSubtitle(pgs, 'direct', tracks, abs), { do: 'select', id: 2 });
  assert.deepEqual(logic.planSubtitle(pgs, 'hls', tracks, abs), { do: 'burn', index: 4 });
});

test('audio: mpv switches by itself on the file, the server makes a new HLS stream', async () => {
  const { logic } = await load();
  const tracks = [{ id: 1, type: 'audio', ffIndex: 1, external: false }, { id: 2, type: 'audio', ffIndex: 2, external: false }];
  assert.deepEqual(logic.planAudio(2, 'direct', tracks), { do: 'select', id: 2 });
  assert.deepEqual(logic.planAudio(7, 'direct', tracks), { do: 'restart' });
  assert.deepEqual(logic.planAudio(2, 'hls', tracks), { do: 'restart' });
});

test('reports carry what the website sends', async () => {
  const { logic } = await load();
  assert.deepEqual(logic.reportBody({ ticket: 'T', mode: 'hls' }, 'progress', { position: -1, duration: 0, paused: false, audio: 1, subtitle: null }),
    { ticket: 'T', event: 'progress', position_s: 0, duration_s: 0, paused: false, transcoded: true, audio: 1 });
  assert.deepEqual(logic.reportBody({ ticket: 'T', mode: 'direct' }, 'stop', { position: 99.5, duration: 100, paused: true, audio: null, subtitle: 3 }),
    { ticket: 'T', event: 'stop', position_s: 99.5, duration_s: 100, paused: true, transcoded: false, subtitle: 3 });
});

test('chapters: the one playing', async () => {
  const { logic } = await load();
  const ch = [{ name: 'A', start_s: 0 }, { name: 'B', start_s: 100 }];
  assert.equal(logic.chapterAt(ch, 50), 0);
  assert.equal(logic.chapterAt(ch, 100), 1);
  assert.equal(logic.chapterAt([], 5), -1);
});

test('mpv track-list and chapter-list JSON', async () => {
  const { parse } = await load();
  const json = JSON.stringify([
    { id: 1, type: 'video', codec: 'hevc', 'ff-index': 0, selected: true },
    { id: 1, type: 'audio', lang: 'eng', title: 'Stereo', 'ff-index': 1, default: true, selected: true },
    { id: 2, type: 'sub', external: true, 'external-filename': 'https://x/s.vtt', selected: false },
    { id: 3, type: 'other' },
  ]);
  const t = parse.parseTracks(json);
  assert.equal(t.length, 3);
  assert.deepEqual(t[1], { id: 1, type: 'audio', title: 'Stereo', lang: 'eng', codec: undefined, ffIndex: 1, external: false,
    externalFilename: undefined, selected: true, default: true, forced: false });
  assert.equal(t[2].externalFilename, 'https://x/s.vtt');
  assert.deepEqual(parse.parseTracks('not json'), []);
  assert.deepEqual(parse.parseChapters(JSON.stringify([{ title: 'Opening', time: 0 }, { time: 61.5 }])),
    [{ title: 'Opening', time: 0 }, { title: 'Chapter 2', time: 61.5 }]);
  assert.equal(parse.num(1 / 3), '0.333333');
  assert.equal(parse.num(NaN), '0');
});

// Download subtitles: a stored online subtitle is "o<id>" beside the file's
// stream indexes, as on the website and in PUT .../subtitle-choice.
const online = (over) => ({ id: 7, label: 'English · OpenSubtitles', language: 'en', source: 'opensubtitles', release: 'Film.2015.1080p\nFilm.2015.720p',
  hearing_impaired: false, kind: 'text', url: '/api/v1/subtitles/7/file', delay_s: 0.4, can_remove: true, ...over });

test('a subtitle found online is named o<id> and added by its address', async () => {
  const { logic } = await load();
  const info = { subtitles: [sub()] };
  assert.equal(logic.onlineKey(7), 'o7');
  assert.equal(logic.onlineOf('o7', [online()]).id, 7);
  assert.equal(logic.onlineOf(3, [online()]), null);
  const t = logic.trackOf('o7', info, [online()]);
  assert.equal(t.url, '/api/v1/subtitles/7/file');
  assert.equal(t.external, true);
  assert.deepEqual(logic.planSubtitle(t, 'hls', [], abs), { do: 'add', url: 'https://mn.test/api/v1/subtitles/7/file', title: 'English · OpenSubtitles', lang: 'en' });
  // Once mpv lists it, it is selected rather than added again.
  const added = [mpvSub({ id: 4, external: true, externalFilename: 'https://mn.test/api/v1/subtitles/7/file' })];
  assert.deepEqual(logic.planSubtitle(t, 'hls', added, abs), { do: 'select', id: 4 });
  assert.equal(logic.trackOf(3, info, []).index, 3);
  assert.equal(logic.trackOf(null, info, []), null);
});

test('a play starts with the stored subtitle the server names', async () => {
  const { logic } = await load();
  assert.equal(logic.startingSub({ subtitle_index: 3, subtitle_online_id: 7, online_subtitles: [online()] }), 'o7');
  assert.equal(logic.startingSub({ subtitle_index: 3, subtitle_online_id: 9, online_subtitles: [online()] }), 3);
  assert.equal(logic.startingSub({ subtitle_index: null, online_subtitles: [] }), null);
});

test('a pick is remembered as the website sends it, and reports name only the file\'s tracks', async () => {
  const { logic } = await load();
  assert.deepEqual(logic.choiceBody('T', null, null), { ticket: 'T', track: '', language: '', forced: false, hearing_impaired: false });
  assert.deepEqual(logic.choiceBody('T', 'o7', logic.onlineTrack(online())), { ticket: 'T', track: 'o7', language: 'en', forced: false, hearing_impaired: false });
  assert.equal(logic.choiceBody('T', 3, sub({ language: 'eng', forced: true })).track, '3');
  const body = (s) => logic.reportBody({ ticket: 'T', mode: 'hls' }, 'progress', { position: 1, duration: 2, paused: false, audio: null, subtitle: s });
  assert.equal(body('o7').subtitle, undefined);
  assert.equal(body(3).subtitle, 3);
});

test('a search result reads as its release and its source', async () => {
  const { logic } = await load();
  assert.deepEqual(logic.resultLines({ release: 'Film.2015.1080p\nFilm.2015.720p', source_label: 'OpenSubtitles', downloads: 12345 }),
    { name: 'Film.2015.1080p', meta: 'OpenSubtitles · 12,345 downloads' });
  assert.deepEqual(logic.resultLines({ release: '', source_label: 'SubDL', downloads: 0 }), { name: 'SubDL', meta: 'SubDL' });
});
