'use strict';

// Linux desktop integration test, including the packaged executable when supplied.
// Requires Xvfb and xdotool on PATH. Every launch uses a disposable display,
// workspace, home and Electron profile.
const assert = require('node:assert/strict');
const { execFile, spawn } = require('node:child_process');
const { createHash } = require('node:crypto');
const { once } = require('node:events');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { setTimeout: sleep } = require('node:timers/promises');
const { promisify } = require('node:util');
const { chromium } = require('playwright-core');

const execute = promisify(execFile);
const desktop = path.resolve(__dirname, '..');
const args = process.argv.slice(2);
if (args.length && (args.length !== 2 || args[0] !== '--packaged')) {
  throw Error('Usage: node desktop/test/smoke.cjs [--packaged /path/to/Mu]');
}
const binary = args.length ? path.resolve(args[1]) : process.env.ELECTRON_PATH || require('electron');
const appArgs = args.length ? [] : [desktop];
const initial = '# Desk\n\nReady.';

async function until(test, why, timeout = 15000) {
  const end = Date.now() + timeout;
  do {
    const result = await test();
    if (result) return result;
    await sleep(75);
  } while (Date.now() < end);
  throw Error('Timed out waiting for ' + why);
}

// A private process group makes cleanup safe even if Electron failed to start.
function stopGroup(child) {
  if (!child?.pid) return;
  try { process.kill(-child.pid, 'SIGKILL'); } catch (e) { if (e.code !== 'ESRCH') throw e; }
}

async function helperPID(parent) {
  const { stdout } = await execute('ps', ['--ppid', String(parent), '-o', 'pid=,comm=']);
  const match = stdout.match(/^\s*(\d+)\s+mu-workspace\s*$/m);
  return match && Number(match[1]);
}

async function launchAndEdit(env, notes, note, restart) {
  const child = spawn(binary, [
    '--ozone-platform=x11', '--remote-debugging-port=0', ...appArgs, '--dir', notes,
  ], { env, cwd: path.dirname(notes), stdio: ['ignore', 'ignore', 'pipe'], detached: true });
  // The child may fail before Electron starts (e.g. an invalid binary).
  const exited = once(child, 'close');
  let startupError;
  exited.catch(error => { startupError = error; });
  let log = '';
  child.stderr.on('data', chunk => { log = (log + chunk).slice(-32768); });
  const xd = (...xs) => execute('xdotool', xs, { env }).then(r => r.stdout.trim());
  let closed = false;
  try {
    const endpoint = await until(() => {
      if (startupError) throw startupError;
      if (child.exitCode !== null || child.signalCode) throw Error('Electron exited before ready: ' + log);
      return log.match(/DevTools listening on (ws:\/\/[^\s]+)/)?.[1];
    }, 'Electron DevTools');
    const browser = await chromium.connectOverCDP(endpoint, { timeout: 10000 });
    const page = await until(() => browser.contexts()[0]?.pages().find(candidate =>
      candidate.url().startsWith('http://127.0.0.1:')), 'Mu workspace page');
    const workspaceURL = page.url();
    await page.waitForFunction(() => typeof window.muFinishEditing === 'function' &&
      document.activeElement?.matches('textarea[inputmode="text"]'), null, { timeout: 20000 });
    assert.equal(await page.evaluate(() => typeof window.require), 'undefined');
    const pid = await until(() => helperPID(child.pid), 'Go workspace child');
    const window = (await xd('search', '--onlyvisible', '--pid', String(child.pid))).split('\n').at(-1);
    await xd('windowfocus', '--sync', window);
    await xd('key', 'ctrl+End');
    if (!restart) {
      await xd('type', '--delay', '15', 'alpha.');
      const session = await page.context().newCDPSession(page);
      for (const text of ['ni', 'nin']) {
        await session.send('Input.imeSetComposition', { text, selectionStart: text.length, selectionEnd: text.length });
        await page.evaluate(() => new Promise(resolve => requestAnimationFrame(resolve)));
      }
      await session.send('Input.insertText', { text: '您' });
      await until(async () => await fs.readFile(note, 'utf8') === initial + 'alpha.您', 'autosave after IME commit');
    }
    const suffix = restart ? '.reopened' : '.exit';
    // Request a real window close immediately after native key delivery. Do
    // not wait for autosave or call the renderer flush ourselves.
    await xd('type', '--delay', '1', suffix);
    await xd('key', 'ctrl+w');
    const [code, signal] = await Promise.race([
      exited, sleep(15000, null, { ref: false }).then(() => { throw Error('Electron did not close: ' + log); }),
    ]);
    assert.equal(signal, null);
    assert.equal(code, 0, log);
    await until(async () => {
      try { await fs.access('/proc/' + pid); return false; }
      catch (error) { if (error.code === 'ENOENT') return true; throw error; }
    }, 'Go workspace process to exit');
    await assert.rejects(fetch(workspaceURL, { signal: AbortSignal.timeout(1500) }), /fetch failed/);
    assert.equal(await fs.readFile(note, 'utf8'), initial + 'alpha.您.exit' + (restart ? suffix : ''));
    closed = true;
  } finally {
    if (!closed) stopGroup(child);
  }
}

async function main() {
  assert.equal(process.platform, 'linux', 'The desktop smoke test uses Linux X11');
  const work = await fs.mkdtemp(path.join(os.tmpdir(), 'mu-electron-smoke-'));
  const notes = path.join(work, 'notes');
  const env = {
    ...process.env, HOME: work, XDG_CONFIG_HOME: path.join(work, 'config'),
    XDG_DATA_HOME: path.join(work, 'data'), XDG_CACHE_HOME: path.join(work, 'cache'),
    XDG_RUNTIME_DIR: path.join(work, 'run'), LIBGL_ALWAYS_SOFTWARE: '1',
  };
  delete env.WAYLAND_DISPLAY;
  delete env.ELECTRON_RUN_AS_NODE;
  delete env.DBUS_SESSION_BUS_ADDRESS;
  let display;
  try {
    await fs.mkdir(env.XDG_RUNTIME_DIR, { mode: 0o700 });
    display = spawn('Xvfb', ['-displayfd', '1', '-screen', '0', '1280x900x24', '-nolisten', 'tcp'], {
      env, detached: true, stdio: ['ignore', 'pipe', 'ignore'],
    });
    let displayNumber = '';
    display.stdout.on('data', value => { displayNumber += value; });
    await Promise.race([until(() => /^\d+\n$/.test(displayNumber), 'Xvfb display'), once(display, 'exit').then(() => {
      throw Error('Xvfb stopped before it was ready');
    })]);
    env.DISPLAY = ':' + displayNumber.trim();
    await fs.mkdir(notes);
    const note = path.join(notes, 'Desk.md');
    await fs.writeFile(note, initial);
    const marker = createHash('sha256').update(notes).digest('hex') + '.json';
    const config = path.join(env.XDG_CONFIG_HOME, 'Mu', 'workspaces');
    await fs.mkdir(config, { recursive: true });
    await fs.writeFile(path.join(config, marker), JSON.stringify({ current: 'Desk.md', keySound: 'Off' }));
    await launchAndEdit(env, notes, note, false);
    await launchAndEdit(env, notes, note, true);
    console.log('PASS Electron keyboard input, IME, immediate close, persisted reopen and helper cleanup');
  } finally {
    stopGroup(display);
    await fs.rm(work, { recursive: true, force: true });
  }
}
main().catch(error => { console.error(error); process.exitCode = 1; });
