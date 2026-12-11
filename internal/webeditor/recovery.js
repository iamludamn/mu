// Keep the full draft and only the replaced portion of its baseline. This
// preserves exact mixed line endings and Unicode without storing two copies
// of an otherwise unchanged large file.
function snapshot(path, previous, text) {
  let from = 0, oldEnd = previous.length, to = text.length;
  while (from < oldEnd && from < to && previous.charCodeAt(from) === text.charCodeAt(from)) from++;
  while (oldEnd > from && to > from && previous.charCodeAt(oldEnd - 1) === text.charCodeAt(to - 1)) {
    oldEnd--;
    to--;
  }
  return {version:1, path, text, from, to, removed:previous.slice(from, oldEnd)};
}

function saveRequest(record) {
  // Documents staged by the previous WASM client use byte offsets and SHA-256.
  if (typeof record?.Edit?.Path === 'string' && typeof record.Text === 'string') {
    return {op:'store.savePatch', data:record.Edit, path:record.Edit.Path, text:record.Text};
  }
  const {version, path, text, from, to, removed} = record || {};
  if (version !== 1 || typeof path !== 'string' || typeof text !== 'string' || typeof removed !== 'string' ||
      !Number.isSafeInteger(from) || !Number.isSafeInteger(to) || from < 0 || from > to || to > text.length) {
    throw Error('Unrecognized recovery record');
  }
  const previous = text.slice(0, from) + removed + text.slice(to);
  return {op:'store.save', data:{path, previous, text}, path, text};
}

async function saveRecoveredCopy(rpc, path, id, text) {
  const stem = path.split('/').pop().replace(/\.md$/i, '');
  for (let n = 1; ; n++) {
    const suffix = ' (recovered ' + id + ')' + (n === 1 ? '' : ' ' + n) + '.md';
    const chars = [...stem];
    while (new TextEncoder().encode(chars.join('') + suffix).length > 255 && chars.length) chars.pop();
    const name = chars.join('') + suffix;
    try { await rpc('store.create', {path:name, text}); return name; }
    catch (e) {
      if (e.code !== 'exists') throw e;
      if (await rpc('store.read', {path:name}) === text) return name;
    }
  }
}

// Initialize before indexing the notebook. Calling preserve at page dismissal
// is synchronous; editing and selection events never need to serialize a note.
export async function createRecovery(directory, rpc, env = globalThis, {beacon = true} = {}) {
  const digest = await env.crypto.subtle.digest('SHA-256', new TextEncoder().encode(directory));
  const prefix = 'mu-draft-' + Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, '0')).join('') + '-';
  let local;
  try { local = env.localStorage; } catch { /* Private browsing may deny storage. */ }
  let owner, key, staged;

  function clear(note) {
    if (!note || owner !== note) return;
    try { local?.removeItem(key); } catch { /* A previously staged record can be replayed idempotently. */ }
    owner = key = staged = undefined;
  }

  function preserve(note) {
    if (!note?.dirty) { clear(note); return true; }
    if (note !== owner) {
      owner = note;
      key = prefix + env.crypto.randomUUID();
      staged = undefined;
    }
    const previous = note.baseline, text = note.text();
    if (previous === text) { clear(note); return true; }
    const serialized = JSON.stringify(snapshot(note.path, previous, text));
    let saved = false;
    if (local) {
      try {
        if (serialized !== staged || local.getItem(key) !== serialized) local.setItem(key, serialized);
        saved = true;
      } catch { /* Full or disabled storage: the caller may prompt before unloading. */ }
    }
    // The host performs the same compare-and-swap as autosave. A queued
    // beacon alone cannot guarantee durability if the note has changed on disk.
    if (beacon && serialized !== staged && previous.length + text.length <= 65536) {
      try {
        const body = new Blob([JSON.stringify({Op:'store.save', Data:{path:note.path, previous, text}})], {type:'application/json'});
        if (body.size <= 65536) env.navigator?.sendBeacon?.('rpc', body);
      } catch { /* The stored snapshot remains available for the next load. */ }
    }
    if (saved) staged = serialized;
    return saved;
  }

  async function restore() {
    const notices = [];
    if (!local) return notices;
    const keys = [];
    try {
      for (let i = 0; i < local.length; i++) {
        const key = local.key(i);
        if (key?.startsWith(prefix) && /^[a-zA-Z0-9-]{1,64}$/.test(key.slice(prefix.length))) keys.push(key);
      }
    } catch { return notices; }
    for (const key of keys) {
      try {
        const raw = local.getItem(key);
        if (raw == null) continue;
        const request = saveRequest(JSON.parse(raw));
        try { await rpc(request.op, request.data); }
        catch (e) {
          if (e.code !== 'conflict' && e.code !== 'missing') throw e;
          const name = await saveRecoveredCopy(rpc, request.path, key.slice(prefix.length), request.text);
          notices.push('Recovered unsaved changes in ' + name);
        }
        // Another tab can stage a newer edit while the request is in flight.
        if (local.getItem(key) === raw) local.removeItem(key);
      } catch (e) { notices.push('Could not recover a draft: ' + (e.message || e)); }
    }
    return notices;
  }
  return {preserve, clear, restore};
}
