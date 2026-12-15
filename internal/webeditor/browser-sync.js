// The desktop sync protocol identifies note bodies by SHA-256 of their UTF-8 bytes.
// Use the same identity for both conditional HTTP writes and local checkpoints.
const encoder = new TextEncoder();
const maxBytes = 16 * 1024 * 1024;

async function revision(bytes) {
  const digest = await crypto.subtle.digest('SHA-256', bytes);
  return Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2, '0')).join('');
}

function endpoint(input) {
  const url = new URL(input);
  const loopback = url.hostname === 'localhost' || url.hostname === '[::1]' || /^127\.[\d.]+$/.test(url.hostname);
  if (url.username || url.password || url.search || url.hash ||
      !(url.protocol === 'https:' || url.protocol === 'http:' && loopback)) {
    throw Error('Use an HTTPS server URL, or HTTP on localhost.');
  }
  return url.href.replace(/\/+$/, '');
}

async function request(config, route, method = 'GET', headers = {}, body, signal) {
  const response = await fetch(config.URL + route, {
    method, body, redirect:'error', credentials:'omit', cache:'no-store',
    signal:signal || AbortSignal.timeout(30000),
    headers:{Authorization:'Bearer ' + config.Token, ...headers,
      ...(config.Workspace ? {'Mu-Workspace':config.Workspace} : {})},
  });
  if (!response.ok) throw Object.assign(
    Error('Mu server returned HTTP ' + response.status + ' for ' + method + ' ' + route.split('?')[0] + '.'),
    {status:response.status});
  return response;
}

// Never derive a server or credentials from an incoming link. Recheck the
// profile for each operation so disconnecting in another tab takes effect.
export function browserSpaceAccess(localRPC, target) {
  const note = 'path' in target;
  const key = note ? 'path' : 'spaceId';
  async function call(route, body) {
    const config = await localRPC('sync.get', {key:'connection'});
    if (!config?.Token || !config.Workspace || config.URL !== location.origin) {
      throw Object.assign(Error('请在此浏览器通过 Cloud sync 连接当前 Mu 服务，再重试。'), {status:401});
    }
    const response = body
      ? await request(config, route, 'POST', {'Content-Type':'application/json'}, JSON.stringify(body))
      : await request(config, route);
    const value = await response.json();
    if (!value?.revision || (body ? !value.event?.id : value[key] !== target[key])) throw Error('Invalid document.');
    return value;
  }
  return {
    async read(revision, eventsRevision) {
      const query = new URLSearchParams(note ? {path:target.path} : {space_id:target.spaceId});
      if (revision) query.set('known_revision', revision);
      if (note && eventsRevision) query.set('known_events_revision', eventsRevision);
      const value = await call('/v1/space?' + query);
      // A note keeps the same content hash when its comments change.
      if (note && !value.eventsRevision) throw Error('Missing comment version.');
      if (value.unchanged) {
        if (value.revision !== revision || (note && value.eventsRevision !== eventsRevision)) {
          throw Error('Invalid document version.');
        }
      } else if (typeof value.markdown !== 'string' || !Array.isArray(value.events)) {
        throw Error('Invalid document.');
      }
      return value;
    },
    comment(revision, {quote, quoteStart, body, id, version}) {
      return call('/v1/space/comment', {[key]:target[key],revision,quote,quoteStart,body,id,version});
    },
  };
}

async function manifest(config) {
  const data = await (await request(config, '/v1/notes')).json();
  if (typeof data.workspace !== 'string' || !/^[^\x00-\x1f\x7f]+$/.test(data.workspace) ||
      !data.notes || typeof data.notes !== 'object' || Array.isArray(data.notes)) {
    throw Error('Invalid Mu notebook manifest.');
  }
  const notes = new Map(Object.entries(data.notes));
  for (const [path, rev] of notes) {
    if (!/\.md$/i.test(path) || /[\\:\0]/.test(path) || path.split('/').some(p => !p || p.startsWith('.')) ||
        typeof rev !== 'string' || !/^[a-f0-9]{64}$/.test(rev)) throw Error('Invalid note in the cloud manifest.');
  }
  return {id:data.workspace, notes, updates:data.updates === true};
}

async function download(config, route, expected) {
  const res = await request(config, route);
  if (Number(res.headers.get('Content-Length')) > maxBytes) throw Error('Cloud note exceeds 16 MiB.');
  const bytes = await res.arrayBuffer();
  if (bytes.byteLength > maxBytes || await revision(bytes) !== expected) {
    throw Error('Cloud note changed during download. Sync again.');
  }
  return new TextDecoder('utf-8', {fatal:true, ignoreBOM:true}).decode(bytes);
}

function uniqueSpellings(paths) {
  const result = new Map();
  for (const path of paths) {
    const folded = path.toLowerCase();
    result.set(folded, result.has(folded) ? null : path);
  }
  return result;
}

function conflictName(path, rev, number) {
  const split = path.lastIndexOf('/') + 1;
  const stem = [...path.slice(split, -3)];
  const suffix = ' (local conflict ' + rev.slice(0, 10) + (number > 1 ? '-' + number : '') + ').md';
  while (encoder.encode(stem.join('') + suffix).length > 255) stem.pop();
  return path.slice(0, split) + stem.join('') + suffix;
}

export function createBrowserSync(localRPC) {
  const get = key => localRPC('sync.get', {key});
  const set = (key, value) => localRPC('sync.set', {key, value});
  async function lock(job) {
    if (!navigator.locks) throw Error('Cloud sync requires a browser with Web Locks on HTTPS or localhost.');
    return navigator.locks.request('mu-notebook-sync', job);
  }
  const known = new Map();
  let statusText = '', notice = '', pending, supportsUpdates = false;

  async function read(path) {
    try { return await localRPC('store.read', {path}); }
    catch (error) { if (error.code === 'missing') return null; throw error; }
  }

  async function reconcile(config, remote) {
    const prefix = 'base:' + config.Workspace + ':';
    const uploads = 'pending:' + config.Workspace + ':';
    const base = new Map(Object.entries(await localRPC('sync.list', {prefix})));
    const local = new Map((await localRPC('sync.files')).map(entry => [entry.Path, entry.Modified]));
    for (const path of known.keys()) if (!local.has(path)) known.delete(path);
    const checkpoint = async (path, rev) => {
      if ((base.get(path) || null) === rev) return;
      await set(prefix + path, rev);
      if (rev === null) base.delete(path); else base.set(path, rev);
    };

    // A reload or lost response can leave an accepted write unconfirmed.
    // Resolve it before interpreting an old upload as a competing edit.
    const attempts = new Map(Object.entries(await localRPC('sync.list', {prefix:uploads})));
    for (const [path, {previous, sent}] of attempts) {
      const current = remote.get(path) ?? null;
      if ((base.get(path) ?? null) === previous) {
        if (current === previous) continue; // A delayed request could still commit.
        if (sent.includes(current)) await checkpoint(path, current);
      }
      await set(uploads + path, null);
      attempts.delete(path);
    }

    // The server accepts case-only renames as one transaction, including all
    // files moved by a change to a folder's spelling.
    const moves = new Map();
    const localNames = uniqueSpellings(local.keys()), remoteNames = uniqueSpellings(remote.keys());
    for (const [old] of base) {
      const next = localNames.get(old.toLowerCase());
      if (!local.has(old) && next && old !== next && remoteNames.get(old.toLowerCase()) === old) {
        moves.set(old, {to:next, revision:remote.get(old)});
      }
    }
    if (moves.size) {
      await request(config, '/v1/rename', 'POST', {'Content-Type':'application/json'}, JSON.stringify(Object.fromEntries(moves)));
      for (const [old, move] of moves) {
        remote.set(move.to, move.revision); remote.delete(old);
        await checkpoint(move.to, base.get(old)); await checkpoint(old, null);
      }
    }
    for (const [old, rev] of [...base]) {
      const incoming = remoteNames.get(old.toLowerCase());
      if (remote.has(old) || !incoming || old === incoming || localNames.get(old.toLowerCase()) !== old) continue;
      // Keep unpushed content and local events attached to a case-only rename
      // coming from another client. Reconcile the body at the new spelling.
      await localRPC('sync.rename', {path:old, to:incoming});
      local.set(incoming, local.get(old)); local.delete(old);
      await checkpoint(incoming, rev); await checkpoint(old, null);
    }

    // Publish new names before processing deletions from a normal rename.
    const paths = new Set([...local.keys(), ...remote.keys(), ...base.keys()]);
    const queue = [...paths].sort((a, b) => Number(!local.has(a)) - Number(!local.has(b)));
    let pushed = 0, pulled = 0;
    const copies = [];
    for (const path of queue) {
      const stamp = local.get(path);
      const previous = base.get(path) || null, cloud = remote.get(path) || null;
      if (stamp && known.get(path)?.stamp === stamp && known.get(path).rev === cloud && cloud === previous) continue;
      const text = await read(path);
      if (stamp && text === null) throw Error(path + ' moved or was deleted during sync. Sync again.');
      const bytes = text === null ? null : encoder.encode(text);
      const rev = bytes ? await revision(bytes) : null;
      if (stamp && text !== null) known.set(path, {stamp, rev}); else known.delete(path);
      const route = '/v1/note?path=' + encodeURIComponent(path);
      if (rev === cloud) {
        await checkpoint(path, rev);
      } else if (cloud === previous || (!cloud && rev && rev !== previous)) {
        if (bytes && bytes.length > maxBytes) throw Error(path + ' exceeds the cloud limit of 16 MiB.');
        const headers = cloud ? {'If-Match':'"' + cloud + '"'} : {'If-None-Match':'*'};
        const prior = attempts.get(path);
        const sent = prior?.previous === previous ? prior.sent : [];
        if (!sent.includes(rev)) await set(uploads + path, {previous, sent:[...sent, rev]});
        await request(config, route, text === null ? 'DELETE' : 'PUT', headers, bytes);
        await checkpoint(path, rev);
        await set(uploads + path, null);
        pushed++;
      } else {
        const incoming = cloud ? await download(config, route, cloud) : null;
        if (text !== null && rev !== previous && cloud) {
          // Save the losing version first. Its digest makes retries idempotent.
          for (let n = 1; ; n++) {
            const copy = conflictName(path, rev, n);
            if (remote.get(copy) !== rev && (remote.has(copy) || base.has(copy))) continue;
            const saved = await read(copy);
            if (saved !== null && saved !== text) continue;
            if (saved === null) await localRPC('sync.apply', {path:copy, previous:null, text});
            if (!paths.has(copy)) { paths.add(copy); queue.push(copy); }
            copies.push(copy);
            break;
          }
        }
        await localRPC('sync.apply', {path, previous:text, text:incoming});
        await checkpoint(path, cloud);
        pulled++;
      }
    }
    return 'Cloud sync · ' + pushed + ' uploaded, ' + pulled + ' downloaded' +
      (copies.length ? ' · Kept local edits in ' + copies.join(', ') : '');
  }

  async function perform(config, snapshot) {
    notice = '';
    statusText = 'Syncing…';
    try {
      const {id, notes, updates} = snapshot || await manifest(config);
      if (id !== config.Workspace) throw Error('The server now identifies a different notebook. Sync stopped.');
      statusText = await reconcile(config, notes);
      supportsUpdates = updates;
    } catch (error) {
      statusText = notice = error.message;
      throw error;
    }
  }

  return {
    async waitReveal({key, ack = ''}, signal) {
      const config = await get('connection');
      if (!config) throw Error('No connected notebook.');
      const route = '/v1/reveal?' + new URLSearchParams({key,ack});
      return (await request(config, route, 'GET', {}, undefined, signal)).json();
    },
    async updates(path) {
      if (pending) await pending;
      if (!supportsUpdates) return;
      const config = await get('connection');
      if (!config) return;
      const base = await get('base:' + config.Workspace + ':' + path);
      if (!base) return;
      const res = await request(config, '/v1/updates?path=' + encodeURIComponent(path), 'GET', {'If-Match':'"' + base + '"'});
      const {events} = await res.json();
      if (!Array.isArray(events) || events.some(e => !e || e.kind !== 'update' || e.author !== 'agent' ||
          typeof e.id !== 'string' || !e.id || typeof e.createdAt !== 'string' || !Number.isFinite(Date.parse(e.createdAt)) ||
          [e.summary, e.before, e.after].some(value => value !== undefined && typeof value !== 'string'))) {
        throw Error('Invalid Mu change history.');
      }
      await localRPC('sync.updates', {path, base, workspace:config.Workspace, events});
    },
    async status() {
      const config = await get('connection');
      return config ? {URL:config.URL, Workspace:config.Workspace, Connected:true, Status:statusText, Notice:notice} : {};
    },
    connect({URL, Token}) {
      return lock(async () => {
        if (typeof Token !== 'string' || !Token.trim() || /[\r\n]/.test(Token)) throw Error('Enter a bearer token.');
        const config = {URL:endpoint(URL), Token:Token.trim()};
        const snapshot = await manifest(config);
        const pinned = await get('workspace');
        if (pinned && pinned !== snapshot.id) throw Error('This browser notebook belongs to a different Mu workspace. Open a separate browser profile for the other notebook.');
        config.Workspace = snapshot.id;
        await set('workspace', snapshot.id);
        await set('connection', config);
        await perform(config, snapshot);
      });
    },
    disconnect() {
      return lock(async () => { await set('connection', null); statusText = notice = ''; });
    },
    share(path) {
      // Queue a fresh pass even if a background sync is already in progress.
      return lock(async () => {
        const config = await get('connection');
        if (!config) throw Error('Connect Cloud sync before sharing a note.');
        await perform(config);
        const remote = await manifest(config);
        if (remote.id !== config.Workspace) throw Error('The cloud notebook changed. Check Cloud sync.');
        return {endpoint:config.URL, revision:remote.notes.get(path)};
      });
    },
    sync() {
      if (!pending) pending = lock(async () => {
        const config = await get('connection');
        if (config) await perform(config);
      }).finally(() => { pending = undefined; });
      return pending;
    },
  };
}
