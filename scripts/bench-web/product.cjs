'use strict';

const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { createHash } = require('node:crypto');
const { once } = require('node:events');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { setTimeout: sleep } = require('node:timers/promises');
const { chromium } = require('playwright-core');

const section = '## Riverside\n\nAlong the bank there was a **small sign** at the crossing. 江边有一座木桥。\n\n> A quiet quote with `inline code`.\n\n- [ ] Remember the bridge\n\n';
const args = process.argv.slice(2);
const soundOption = args.find(arg => arg.startsWith('--sound='));
const sound = soundOption?.slice('--sound='.length);
if (soundOption && !['Off', 'Creamy', 'Thocky', 'Tactile'].includes(sound)) {
  throw new Error('Unknown Mu sound setting: ' + sound);
}
const sizes = soundOption ? [300] : [1, 60, 300];
const samples = 22;
const warmup = 5;
const passes = samples + warmup;

// Measure inside the page so automation and SSH transport are outside the
// interval. Sample the first animation frame after the input event.
function installFrameProbe() {
  let armed;
  window.muFrameProbe = {
    arm(event) {
      if (armed) throw new Error('Previous browser frame did not finish');
      let resolve, reject;
      this.promise = new Promise((yes, no) => { resolve = yes; reject = no; });
      this.promise.catch(() => {});
      const timer = setTimeout(() => reject(new Error('No browser frame followed ' + event)), 10000);
      armed = {event, resolve, timer};
    },
  };
  for (const kind of ['keydown', 'beforeinput', 'compositionupdate', 'compositionend']) {
    document.addEventListener(kind, event => {
      if (armed?.event !== event.type || armed.start !== undefined) return;
      const current = armed;
      current.start = performance.now();
      requestAnimationFrame(() => {
        armed = undefined;
        clearTimeout(current.timer);
        current.resolve(performance.now() - current.start);
      });
    }, true);
  }
}

// Observe playback on the live context without sending sound to the speakers.
function installAudioProbe() {
  window.muAudioSignal = false;
  window.muAudioRan = false;
  const start = AudioBufferSourceNode.prototype.start;
  AudioBufferSourceNode.prototype.start = function (...args) {
    const result = start.apply(this, args);
    if (this.context instanceof AudioContext) {
      window.muAudioRan ||= this.context.state === 'running';
      window.muAudioSignal ||= this.buffer.getChannelData(0).some(value => value !== 0);
    }
    return result;
  };
}

function stats(samples) {
  const sorted = [...samples].sort((a, b) => a - b);
  const pick = i => Number(sorted[i].toFixed(3));
  return {p50_ms: pick(sorted.length >> 1), p95_ms: pick(Math.floor((sorted.length - 1) * .95)), samples: sorted.length};
}

async function expectSaved(filename, expected) {
  let actual;
  for (let attempt = 0; attempt < 80; attempt++) {
    actual = await fs.readFile(filename, 'utf8');
    if (actual === expected) return;
    await sleep(75);
  }
  let offset = 0;
  while (offset < expected.length && actual[offset] === expected[offset]) offset++;
  throw new Error('Unexpected Markdown in ' + path.basename(filename) +
    ' at offset ' + offset + ', expected ' + JSON.stringify(expected.slice(offset, offset + 24)) +
    ', got ' + JSON.stringify(actual.slice(offset, offset + 24)));
}

function hostURL(host) {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('Workspace host did not report its local URL')), 20000);
    let output = '';
    host.stdout.on('data', data => {
      output += data;
      const found = output.match(/http:\/\/127\.0\.0\.1:\d+\/[^/\s]+\/\r?\n/);
      if (found) { clearTimeout(timer); resolve(found[0].trim()); }
    });
    host.once('exit', () => { clearTimeout(timer); reject(new Error('Workspace host exited')); });
    host.once('error', error => { clearTimeout(timer); reject(error); });
  });
}

async function measure(page, url, directory, bodies, modifier) {
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(installFrameProbe);
  if (soundOption) await page.addInitScript(installAudioProbe);
  const ready = () => page.waitForFunction(() =>
    typeof muFinishEditing === 'function' && document.activeElement?.matches('.cm-content'));
  await page.goto(url);
  await ready();
  const cdp = await page.context().newCDPSession(page);
  const draw = () => page.evaluate(() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(done))));
  const command = async text => {
    await page.keyboard.press(modifier + '+k');
    await draw();
    await page.keyboard.insertText(text);
    await draw();
    await page.keyboard.press('Enter');
    // The new note may take longer than two frames to load.
    await page.waitForFunction(file => document.querySelector('.mu-note-title')?.title === file &&
      document.activeElement?.matches('.cm-content'), text);
    await draw();
  };
  const frame = async (event, action) => {
    await page.evaluate(e => window.muFrameProbe.arm(e), event);
    await action();
    return page.evaluate(() => window.muFrameProbe.promise);
  };

  for (const [i, body] of bodies.entries()) {
    const file = sizes[i] + '.md';
    if (i) await command(file);
    await page.keyboard.press(modifier + '+End');
    await draw();
    const latin = [], ime = [];
    for (let j = 0; j < passes; j++) {
      const t = soundOption
        ? await frame('keydown', () => page.keyboard.press('x'))
        : await frame('beforeinput', () => cdp.send('Input.insertText', {text: 'x'}));
      if (sound && sound !== 'Off' && j === warmup - 1) {
        await page.waitForFunction(() => window.muAudioSignal && window.muAudioRan, undefined, {timeout: 10000});
      }
      if (j >= warmup) latin.push(t);
    }
    const expected = body + ' ' + 'x'.repeat(passes);
    await expectSaved(path.join(directory, file), expected);
    for (let j = 0; j < passes; j++) {
      let duration = 0;
      for (const text of ['ni', 'nin']) {
        duration += await frame('compositionupdate', () => cdp.send('Input.imeSetComposition', {
          text, selectionStart: text.length, selectionEnd: text.length,
        }));
      }
      duration += await frame('compositionend', () => cdp.send('Input.insertText', {text: '您'}));
      if (j >= warmup) ime.push(duration);
    }
    const final = expected + ' ' + '您'.repeat(passes);
    await expectSaved(path.join(directory, file), final);
    const result = {bytes: Buffer.byteLength(body), latin: stats(latin), ime: stats(ime)};
    if (soundOption) {
      result.sound = sound;
      result.nonzeroAudio = await page.evaluate(() => window.muAudioSignal);
      result.audioRan = await page.evaluate(() => window.muAudioRan);
      assert.equal(result.audioRan, sound !== 'Off');
      assert.equal(result.nonzeroAudio, sound !== 'Off');
      result.samples_ms = {latin, ime};
    }
    if (i === bodies.length - 1) {
      await page.reload();
      await ready();
      await page.keyboard.press(modifier + '+End');
      await draw();
      await page.keyboard.insertText('。');
      await expectSaved(path.join(directory, file), final + '。');
    }
    console.log(JSON.stringify(result));
  }
  assert.deepEqual(errors, []);
  console.log('PASS saved Markdown, IME commit and editing after reload');
}

async function checkMixedProse(page, url, directory) {
  const lines = [
    '中文段落保留两端对齐。'.repeat(8),
    'OMD通过 `server/discover` 检查服务的 `capabilities.extensions["io.modelcontextprotocol/events"]`。',
    '检查服务的 veryLongServiceIdentifierWithoutSpaces 取值。',
    '检查服务的 https://example.test/events 地址。',
  ];
  await fs.writeFile(path.join(directory, 'wrap.md'), '# Wrap\n\n' + lines.join('\n\n'));
  await page.goto(url + '#note=wrap.md');
  const prose = page.locator('.cm-line.mu-prose-line');
  await prose.filter({hasText: 'veryLongServiceIdentifierWithoutSpaces'}).waitFor();
  const aligned = await prose.evaluateAll(rows => rows.map(row => getComputedStyle(row).textAlign === 'justify'));
  assert.deepEqual(aligned, [true, false, false, false]);
  console.log('PASS mixed Chinese prose alignment');
}

async function run() {
  const [binary, executablePath] = args.filter(arg => arg !== soundOption);
  if (!binary) throw new Error('Usage: node product.cjs /path/to/mdnote [/path/to/chromium]');
  const work = await fs.realpath(await fs.mkdtemp(path.join(os.tmpdir(), 'mu-web-bench-')));
  const directory = path.join(work, 'notes');
  const mac = process.platform === 'darwin';
  const configDir = mac ? path.join(work, 'Library', 'Application Support') : path.join(work, 'config');
  const marker = path.join(configDir, 'Mu', 'workspaces', createHash('sha256').update(directory).digest('hex'));
  let browser, host;
  try {
    await fs.mkdir(directory);
    const bodies = sizes.map(n => '# Test note\n\n' + section.repeat(n) + '这里继续写一段');
    for (const [i, body] of bodies.entries()) await fs.writeFile(path.join(directory, sizes[i] + '.md'), body);
    await fs.mkdir(path.dirname(marker), {recursive: true});
    await fs.writeFile(marker + '.json', JSON.stringify({current: sizes[0] + '.md', zoomStep: 2, keySound: sound || 'Off', order: 1}), {flag: 'wx'});
    host = spawn(path.resolve(binary), ['-web', '-dir', directory, '-web-listen', '127.0.0.1:0'], {
      env: {...process.env, HOME: work, CFFIXED_USER_HOME: work, XDG_CONFIG_HOME: configDir}, stdio: ['ignore', 'pipe', 'inherit'],
    });
    const url = await hostURL(host);
    browser = await chromium.launch({headless: true, executablePath, args: ['--mute-audio']});
    console.log('Chromium', browser.version(), process.platform);
    const page = await browser.newPage({viewport: {width: 920, height: 740}, deviceScaleFactor: 1, reducedMotion: 'reduce'});
    await measure(page, url, directory, bodies, mac ? 'Meta' : 'Control');
    await checkMixedProse(page, url, directory);
  } finally {
    if (browser) await browser.close();
    if (host?.pid && host.exitCode === null && host.signalCode === null) {
      const stopped = once(host, 'exit');
      host.kill('SIGINT');
      await stopped;
    }
    await fs.rm(work, {recursive: true, force: true});
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
