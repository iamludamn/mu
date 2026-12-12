// Render short key samples off the live audio graph. Playback never waits for
// synthesis, and the Off setting doesn't create an AudioContext.
const profiles = {
  Thocky: [215, 72, 480, 1350], Creamy: [330, 128, 860, 1900], Tactile: [390, 145, 1200, 2100],
};
const pitches = {normal: 1, space: .76, enter: .84, backspace: .88};
const cache = new Map();
let context;
let last = 0;

async function sample(name, kind) {
  const offline = new OfflineAudioContext(1, 4560, 48000);
  const [start, end, low, high] = profiles[name];
  const pitch = pitches[kind];
  const body = offline.createOscillator();
  body.type = name === 'Thocky' ? 'sine' : 'triangle';
  body.frequency.setValueAtTime(start * pitch, 0);
  body.frequency.exponentialRampToValueAtTime(end * pitch, .042);
  const hit = offline.createGain();
  hit.gain.setValueAtTime(.0001, 0);
  hit.gain.exponentialRampToValueAtTime(.32, .002);
  hit.gain.exponentialRampToValueAtTime(.0001, .044);
  body.connect(hit).connect(offline.destination);
  body.start(); body.stop(.046);
  const noise = offline.createBuffer(1, 4560, 48000);
  const wave = noise.getChannelData(0);
  for (let i = 0; i < wave.length; i++) wave[i] = Math.random() * 2 - 1;
  for (const [freq, gain, at, length] of [[low, .32, 0, .028], [high, .12, 0, .012], [low * 1.6, .05, .044, .014]]) {
    const src = offline.createBufferSource();
    src.buffer = noise;
    const filter = offline.createBiquadFilter();
    filter.type = 'bandpass'; filter.frequency.value = freq * pitch;
    const env = offline.createGain();
    env.gain.setValueAtTime(.0001, at);
    env.gain.exponentialRampToValueAtTime(gain, at + .0015);
    env.gain.exponentialRampToValueAtTime(.0001, at + length);
    src.connect(filter).connect(env).connect(offline.destination);
    src.start(at); src.stop(at + length);
  }
  return offline.startRendering();
}
export function prepareSound(name) {
  if (!profiles[name] || cache.has(name)) return;
  const bank = {};
  cache.set(name, bank);
  for (const kind of Object.keys(pitches)) {
    sample(name, kind).then(buffer => { bank[kind] = buffer; }).catch(() => {});
  }
}
export function playSound(name, kind = 'normal') {
  if (!profiles[name]) return;
  prepareSound(name);
  const buffer = cache.get(name)[kind];
  if (!buffer || performance.now() - last < 8) return;
  context ||= new AudioContext({latencyHint: 'interactive'});
  if (context.state !== 'running') void context.resume().catch(() => {});
  last = performance.now();
  const source = context.createBufferSource();
  source.buffer = buffer;
  source.playbackRate.value = .96 + Math.random() * .09;
  source.connect(context.destination); source.start();
}

const printableCode = /^(Key[A-Z]|Digit\d|Numpad\d|Comma|Period|Slash|Semicolon|Quote|BracketLeft|BracketRight|Backslash|Minus|Equal|Backquote)$/;

function keySound({key, code, keyCode}) {
  const ime = key === 'Process' || key === 'Unidentified' || keyCode === 229;
  switch (ime && code ? code : key) {
    case 'Enter': case 'NumpadEnter': return 'enter';
    case ' ': case 'Space': case 'Tab': return 'space';
    case 'Backspace': case 'Delete': return 'backspace';
  }
  if (key.length === 1 || (ime && printableCode.test(code))) return 'normal';
}

// CodeMirror filters keydown during composition. Observe the editable element
// directly without taking over any of the IME's input or candidate handling.
export function listenForKeySounds(target, play) {
  const controller = new AbortController();
  const options = {capture:true, signal:controller.signal};
  let pending = false, previous = '';
  target.addEventListener('keydown', event => {
    if (event.synthetic) return;
    const shortcut = event.metaKey || event.ctrlKey || event.altKey;
    const kind = keySound(event);
    pending = shortcut || !!kind;
    if (kind && !shortcut) play(kind);
  }, options);
  target.addEventListener('keyup', () => { pending = false; }, options);
  target.addEventListener('compositionupdate', ({data}) => {
    // Some IMEs expose only the preedit string. Count changes to the pinyin
    // once, skipping the final replacement with the selected Chinese text.
    if (!pending && data !== previous && /[a-zü]$/i.test(data)) {
      play(data.length < previous.length ? 'backspace' : 'normal');
    }
    pending = false;
    previous = data;
  }, options);
  const reset = () => { pending = false; previous = ''; };
  target.addEventListener('compositionend', reset, options);
  target.addEventListener('blur', reset, options);
  return {destroy: () => controller.abort()};
}
