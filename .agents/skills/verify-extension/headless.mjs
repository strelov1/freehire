// Runs extension journeys in a Chromium of its own: the build from this checkout, a fresh
// account on a local verify-freehire stack, stand-in pages instead of employers' sites.
// Neither the owner's Chrome nor production is touched. See "Without the owner's Chrome" in
// SKILL.md.
//
//   VERIFY_API_PORT=<port> sh scripts/heavy.sh \
//     node .agents/skills/verify-extension/headless.mjs <journey.mjs> [...]
import { execFileSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { existsSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { pathToFileURL } from 'node:url';

const ROOT = resolve(import.meta.dirname, '../../..');
const API_PORT = Number(process.env.VERIFY_API_PORT ?? 18080);
const WEB = `http://localhost:${API_PORT + 1}`;
const CDP_PORT = API_PORT + 9;
// The id DEV_KEY in extension/wxt.config.ts gives every unpacked build.
const ID = 'ebhfafmnihndlaoibgjnfjhkjlnaencj';
/** The sites a stand-in page can pose as: their every request is answered here. */
const STAND_INS = /(^|\.)(linkedin\.com|licdn\.com|greenhouse\.io)$/;

/** The candidate whose contacts the panel fills. */
const PERSON = {
  full_name: 'Quinn Avery Tester',
  email: 'quinn@example.com',
  phone: '+351 912 345 678',
  location: 'Porto, Portugal',
};

async function until(what, read, timeout = 30_000) {
  const end = Date.now() + timeout;
  for (;;) {
    const value = await read();
    if (value) return value;
    if (Date.now() > end) throw new Error(`waited ${timeout / 1000} s for ${what}`);
    await sleep(200);
  }
}

/** The account the panel signs in to. Without a search profile it offers no Autofill. */
async function signUp(request) {
  const call = async (method, path, data) => {
    const res = await request[method](`${WEB}/api/v1${path}`, { data, headers: { Origin: WEB } });
    if (!res.ok()) throw new Error(`${method} ${path}: ${res.status()} ${await res.text()}`);
    return res;
  };
  const account = { email: `verify+${randomUUID()}@example.com`, password: 'verify-password-123' };
  await call('post', '/auth/register', account);
  await call('post', '/me/onboarding/complete', {});
  await call('put', '/me/profile', { specializations: ['backend'], skills: ['go'] });
  const { data: cv } = await (await call('post', '/me/cvs', { title: 'Verify' })).json();
  const document = { ...cv.document, header: PERSON };
  await call('put', `/me/cvs/${cv.id}`, { title: cv.title, template_id: cv.template_id, document });
}

/** The side panel. Playwright does not list it, so it is driven over the debugging port. */
async function openPanel(context) {
  // sidePanel.open needs a press on a page of the extension.
  const opener = await context.newPage();
  await opener.goto(`chrome-extension://${ID}/sidepanel.html`);
  await opener.evaluate(() => {
    const button = document.createElement('button');
    button.id = 'open-panel';
    button.style.cssText = 'position:fixed;inset:0;z-index:99999';
    button.onclick = async () => chrome.sidePanel.open({ windowId: (await chrome.windows.getCurrent()).id });
    document.body.append(button);
  });
  await opener.click('#open-panel');
  await sleep(1500);
  await opener.close();
  const target = await until('the side panel', async () => {
    const list = await (await fetch(`http://localhost:${CDP_PORT}/json/list`)).json();
    return list.find((t) => t.url.includes('sidepanel.html'));
  });

  const socket = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((done, fail) => Object.assign(socket, { onopen: done, onerror: fail }));
  const waiting = new Map();
  socket.onmessage = ({ data }) => {
    const { id, result, error } = JSON.parse(data);
    waiting.get(id)?.(error ? { error } : result);
    waiting.delete(id);
  };
  // A closed panel answers nothing more: fail the call instead of waiting for it.
  const closed = new Promise((_, fail) => {
    socket.onclose = () => fail(new Error('the side panel closed'));
  });
  closed.catch(() => {});
  let calls = 0;
  const send = (method, params = {}) => {
    const answer = new Promise((done) => waiting.set(++calls, done));
    socket.send(JSON.stringify({ id: calls, method, params }));
    return Promise.race([answer, closed]);
  };
  const read = async (expression) =>
    (await send('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true })).result?.value;
  const text = () => read('document.body.innerText');
  return {
    text,
    sees: (words) => until(`"${words}" in the panel`, async () => (await text()).includes(words)),
    /** Real mouse presses on one spot, `every` ms apart: a later one can land on whatever
     *  has taken the button's place. */
    async press(label, { times = 1, every = 100 } = {}) {
      const spot = await until(`the panel's button "${label}"`, () =>
        read(`(() => {
          const button = [...document.querySelectorAll('button')].find((b) => b.innerText.trim() === ${JSON.stringify(label)});
          button?.scrollIntoView({ block: 'nearest' });
          const box = button?.getBoundingClientRect();
          return box && { x: box.x + box.width / 2, y: box.y + box.height / 2 };
        })()`),
      );
      for (let i = 0; i < times; i++) {
        if (i > 0) await sleep(every);
        for (const type of ['mousePressed', 'mouseReleased']) {
          await send('Input.dispatchMouseEvent', { type, ...spot, button: 'left', clickCount: i + 1 });
        }
      }
    },
    async shot(path) {
      writeFileSync(path, Buffer.from((await send('Page.captureScreenshot')).data, 'base64'));
    },
  };
}

async function run(journeys) {
  const evidence = process.env.VERIFY_EVIDENCE ?? mkdtempSync(join(tmpdir(), 'verify-extension-'));
  const extension = join(ROOT, 'extension');
  if (!existsSync(join(extension, 'node_modules'))) {
    execFileSync('pnpm', ['install', '--frozen-lockfile'], { cwd: extension, stdio: ['ignore', 'ignore', 'inherit'] });
  }
  // Development mode skips .env.production: no production origin, no usage events.
  execFileSync('npx', ['wxt', 'build', '--mode', 'development'], {
    cwd: extension,
    env: { ...process.env, WXT_HIRE_ORIGIN: WEB },
    stdio: ['ignore', 'ignore', 'inherit'],
  });
  const build = join(extension, '.output/chrome-mv3-dev');
  const { chromium } = createRequire(join(ROOT, 'web/package.json'))('@playwright/test');
  const profile = mkdtempSync(join(tmpdir(), 'verify-extension-profile-'));
  let context;
  try {
    context = await chromium.launchPersistentContext(profile, {
      channel: 'chromium',
      args: [
        `--load-extension=${build}`,
        `--disable-extensions-except=${build}`,
        `--remote-debugging-port=${CDP_PORT}`,
      ],
    });
    await signUp(context.request);
    const panel = await openPanel(context);
    const consent = context.waitForEvent('page', (page) => page.url().includes('/extension/connect'));
    await panel.press('Sign in with freehire');
    await (await consent).getByRole('button', { name: 'Connect' }).click();
    await until('the panel to sign in', async () => !(await panel.text()).includes('Sign in with freehire'));

    const page = context.pages()[0];
    let html = '';
    await context.route(
      (url) => STAND_INS.test(url.hostname),
      (route) =>
        route.fulfill({
          contentType: 'text/html; charset=utf-8',
          body: route.request().resourceType() === 'document' ? html : '',
        }),
    );
    const show = async (body, url) => {
      if (!STAND_INS.test(new URL(url).hostname)) throw new Error(`no stand-in for ${url}, it would open the real site`);
      html = body;
      await page.goto(url);
      await page.bringToFront();
      // The panel drops its button while it reads a new page, sooner than a person presses.
      await sleep(1000);
      return page;
    };
    for (const journey of journeys) {
      const name = basename(journey, '.mjs');
      const shot = async (step) => {
        await page.screenshot({ path: join(evidence, `${name}-${step}-page.png`) });
        await panel.shot(join(evidence, `${name}-${step}-panel.png`));
      };
      const { default: drive } = await import(pathToFileURL(resolve(journey)));
      try {
        await drive({ panel, show, shot, sleep, person: PERSON });
        console.log(`ok    ${name}`);
      } catch (err) {
        process.exitCode = 1;
        console.log(`FAIL  ${name}: ${err.message}`);
        console.log(`--- the panel said\n${await panel.text()}`);
        await shot('failed');
      }
    }
  } finally {
    await context?.close();
    rmSync(profile, { recursive: true, force: true });
    console.log(`Evidence: ${evidence}`);
  }
}

await run(process.argv.slice(2));
