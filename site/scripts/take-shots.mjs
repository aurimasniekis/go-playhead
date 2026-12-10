// Takes the screenshots in public/screenshots from the real web UI, running against the fake Spotify
// (cmd/fakespotify) with an invented streaming history imported through the UI. Nothing here is real listening data.
//
// Needs: the binary (make build), the web dependencies (make web-deps) and Playwright's Chromium
// (make e2e-install; never --with-deps). Run it with: make site-shots
// Set SHOTS_BROWSER_ARGS (space separated) when Chromium needs flags in your environment, for example in a container.
import { spawn, execFileSync } from 'node:child_process';
import { createRequire } from 'node:module';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..', '..');
const out = path.join(root, 'site', 'public', 'screenshots');
const bin = path.join(root, 'bin', 'playhead');
if (!fs.existsSync(bin)) throw new Error('bin/playhead is missing: run make build first');
const { chromium, devices } = createRequire(path.join(root, 'web', 'package.json'))('@playwright/test');

const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'playhead-shots-'));
const fakePort = 19099;
const port = 18080;
const mgmtPort = 19090;
const base = 'http://127.0.0.1:' + port;
const password = crypto.randomBytes(18).toString('base64url');
const children = [];
const env = {
  ...process.env,
  PLAYHEAD_SPOTIFY_CLIENT_ID: 'fake-client-id',
  PLAYHEAD_SPOTIFY_CLIENT_SECRET: 'fake-client-secret',
  PLAYHEAD_SPOTIFY_ACCOUNTS_BASE_URL: 'http://127.0.0.1:' + fakePort,
  PLAYHEAD_SPOTIFY_API_BASE_URL: 'http://127.0.0.1:' + fakePort + '/v1',
  PLAYHEAD_HTTP_PUBLIC_URL: base,
  PLAYHEAD_HTTP_LISTEN: '127.0.0.1:' + port,
  PLAYHEAD_HTTP_MANAGEMENT_LISTEN: '127.0.0.1:' + mgmtPort,
  PLAYHEAD_AUTH_COOKIE_SECURE: 'false',
  PLAYHEAD_DATABASE_PATH: path.join(tmp, 'data', 'playhead.db'),
  PLAYHEAD_LOCALE_TIMEZONE: 'Europe/London',
  PLAYHEAD_ADMIN_PASSWORD: password,
  PLAYHEAD_LOG_LEVEL: 'warn',
};

const stop = () => {
  for (const c of children) c.kill('SIGTERM');
  fs.rmSync(tmp, { recursive: true, force: true });
};
process.on('exit', stop);
process.on('SIGINT', () => process.exit(130));

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function waitFor(url, what) {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(url)).ok) return;
    } catch {}
    await sleep(200);
  }
  throw new Error('timed out waiting for ' + what);
}

// An invented export: eight artists, about 200 days, evenings and weekends busier. Rows are Spotify's extended
// streaming history format. The URIs are not Spotify's, so the tracks keep the names written here.
function makeExport() {
  const artists = [
    ['Marlowe Vale', [['Harbour Lights', 'Tidewater'], ['Slow Tide', 'Tidewater'], ['Paper Kites', 'Low Season'], ['Night Bus Home', 'Low Season']]],
    ['The Quiet Orchard', [['Glass Garden', 'Fieldwork'], ['Second Wind', 'Fieldwork'], ['Low Sun', 'Fieldwork'], ['Salt and Honey', 'Almanac']]],
    ['Juniper Lane', [['Short One', 'Small Hours'], ['Lantern', 'Small Hours'], ['Northbound', 'Small Hours']]],
    ['Cassette Tide', [['Neon Rain', 'Static'], ['Afterglow', 'Static'], ['Pocket Radio', 'Static'], ['Highway 9', 'Replay']]],
    ['Ada Nwosu', [['Morning Light', 'Overtures'], ['Tessellate', 'Overtures'], ['Quiet Rooms', 'Overtures']]],
    ['Brass Meridian', [['Copper Sky', 'Meridian'], ['Dust and Gold', 'Meridian'], ['Wide Open', 'Meridian']]],
    ['Oslo Echo', [['Thaw', 'Frost Works'], ['Aurora Line', 'Frost Works']]],
    ['Pilot Season', [['Rewind', 'Reruns'], ['Season Finale', 'Reruns']]],
  ];
  let seed = 42;
  const rnd = () => ((seed = (seed * 1664525 + 1013904223) % 4294967296) / 4294967296);
  const tracks = [];
  artists.forEach(([artist, list], ai) => {
    for (const [name, album] of list) {
      tracks.push({ artist, name, album, w: (1 / (1 + ai * 0.45)) * (0.4 + rnd()), id: 'X' + String(tracks.length + 1).padStart(2, '0'), dur: (150 + Math.floor(rnd() * 140)) * 1000 });
    }
  });
  const total = tracks.reduce((s, t) => s + t.w, 0);
  const pick = () => {
    let r = rnd() * total;
    for (const t of tracks) if ((r -= t.w) <= 0) return t;
    return tracks[0];
  };
  const today = new Date();
  const end = Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate());
  const rows = [];
  for (let d = 200; d >= 1; d--) {
    const day = new Date(end - d * 86400000);
    const weekend = day.getUTCDay() === 0 || day.getUTCDay() === 6;
    const hours = weekend ? [10, 11, 14, 15, 16, 20, 21, 22] : [7, 8, 12, 13, 18, 19, 20, 21, 22];
    const n = Math.floor((weekend ? 14 : 9) + rnd() * 10);
    const at = Array.from({ length: n }, () => hours[Math.floor(rnd() * hours.length)] + rnd() * 0.9).sort((a, b) => a - b);
    for (const h of at) {
      const t = pick();
      const skipped = rnd() < 0.12;
      rows.push({
        ts: new Date(day.getTime() + h * 3600000).toISOString().replace(/\.\d+Z$/, 'Z'),
        platform: rnd() < 0.7 ? 'Android OS 14 API 34 (Pixel 8)' : 'Windows 11 (10.0.26100) 64bit',
        ms_played: skipped ? Math.floor(8000 + rnd() * 40000) : t.dur - Math.floor(rnd() * 3000),
        conn_country: 'GB',
        master_metadata_track_name: t.name,
        master_metadata_album_artist_name: t.artist,
        master_metadata_album_album_name: t.album,
        spotify_track_uri: 'spotify:track:' + t.id,
        reason_start: rnd() < 0.6 ? 'trackdone' : 'clickrow',
        reason_end: skipped ? 'fwdbtn' : 'trackdone',
        shuffle: rnd() < 0.4,
        skipped,
        offline: false,
        incognito_mode: false,
      });
    }
  }
  const file = path.join(tmp, 'Streaming_History_Audio_2026.json');
  fs.writeFileSync(file, JSON.stringify(rows));
  return file;
}

try {
  fs.mkdirSync(path.join(tmp, 'data'));
  execFileSync('go', ['build', '-o', path.join(tmp, 'fakespotify'), './cmd/fakespotify'], { cwd: root, stdio: 'inherit' });
  const fake = spawn(path.join(tmp, 'fakespotify'), ['-listen', '127.0.0.1:' + fakePort], { stdio: 'ignore' });
  children.push(fake);
  execFileSync(bin, ['admin', 'bootstrap', '--username', 'admin'], { env, stdio: ['ignore', 'ignore', 'inherit'] });
  children.push(spawn(bin, ['serve'], { env, stdio: ['ignore', 'ignore', 'inherit'] }));
  await waitFor('http://127.0.0.1:' + mgmtPort + '/readyz', 'PlayHead');
  const exportFile = makeExport();

  const args = (process.env.SHOTS_BROWSER_ARGS ?? '').split(/\s+/).filter(Boolean);
  const browser = await chromium.launch({ args });
  const common = { timezoneId: 'Europe/London', locale: 'en-GB' };
  const desktop = await browser.newContext({ ...common, viewport: { width: 1440, height: 900 }, deviceScaleFactor: 1 });
  const page = await desktop.newPage();
  const shot = async (p, name) => {
    await p.waitForTimeout(700);
    await p.screenshot({ path: path.join(out, name + '.png') });
    console.log('shot', name);
  };
  const signIn = async (p) => {
    await p.goto(base + '/sign-in');
    await p.getByLabel('Username').fill('admin');
    await p.getByLabel('Password').fill(password);
    await p.getByRole('button', { name: 'Sign in', exact: true }).click();
    await p.waitForURL(base + '/');
  };
  fs.mkdirSync(out, { recursive: true });

  await signIn(page);
  // Connect Spotify: the fake approves at once and redirects back.
  await page.goto(base + '/settings/spotify');
  await page.getByRole('link', { name: 'Connect Spotify' }).or(page.getByRole('button', { name: 'Connect Spotify' })).first().click();
  await page.getByText('Spotify is connected').waitFor();
  // The tracker's first poll follows the connection within seconds; reload until the badge says so.
  for (let i = 0; ; i++) {
    await page.waitForTimeout(1500);
    await page.reload();
    try {
      await page.getByText('Recording', { exact: true }).waitFor({ timeout: 4000 });
      break;
    } catch {
      if (i > 15) throw new Error('the tracker did not start recording');
    }
  }
  await shot(page, 'settings-spotify');

  // Import the invented history through the UI.
  await page.goto(base + '/settings/import');
  await page.locator('input[type=file]').setInputFiles(exportFile);
  await page.getByText(/plays added/).waitFor({ timeout: 60000 });
  await shot(page, 'settings-import');

  // The control buttons act on the fake: pausing is reflected, then playback resumes.
  await page.goto(base + '/');
  await page.getByRole('button', { name: 'Pause', exact: true }).click();
  await page.getByRole('button', { name: 'Play', exact: true }).waitFor({ timeout: 15000 });
  await page.getByRole('button', { name: 'Play', exact: true }).click();
  await page.getByRole('button', { name: 'Pause', exact: true }).waitFor({ timeout: 15000 });
  console.log('check: pause and play reached the fake Spotify');
  await shot(page, 'now-playing');

  await page.goto(base + '/history');
  await page.locator('main li').filter({ hasText: 'Imported' }).first().waitFor();
  await shot(page, 'history');

  await page.goto(base + '/stats?period=90d');
  await page.getByText('Listening time', { exact: true }).first().waitFor();
  await shot(page, 'statistics');
  await page.getByRole('heading', { name: 'When you listen' }).scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, -80));
  await shot(page, 'statistics-patterns');

  await page.goto(base + '/search');
  await page.getByLabel('Search Spotify').fill('harbour');
  await page.waitForTimeout(1500);
  await shot(page, 'search');

  await page.goto(base + '/liked');
  await page.getByRole('list', { name: 'Liked songs' }).waitFor();
  await shot(page, 'liked-songs');

  await page.goto(base + '/mcp');
  await page.getByText('Connect by signing in').waitFor();
  await shot(page, 'mcp');

  // Phone width: iPhone 14 viewport and touch, rendered with Chromium, at 2x.
  const phone = await browser.newContext({ ...devices['iPhone 14'], ...common, deviceScaleFactor: 2, defaultBrowserType: 'chromium' });
  const pp = await phone.newPage();
  await signIn(pp);
  await pp.goto(base + '/');
  await pp.getByRole('button', { name: /Pause|Play/ }).first().waitFor();
  await shot(pp, 'phone-now-playing');
  await pp.goto(base + '/stats?period=90d');
  await pp.getByText('Listening time', { exact: true }).first().waitFor();
  await shot(pp, 'phone-statistics');
  await pp.goto(base + '/history');
  await pp.locator('main li').filter({ hasText: 'Imported' }).first().waitFor();
  await shot(pp, 'phone-history');
  await pp.goto(base + '/liked');
  await pp.getByRole('list', { name: 'Liked songs' }).waitFor();
  await shot(pp, 'phone-liked-songs');
  await browser.close();
} finally {
  stop();
}
