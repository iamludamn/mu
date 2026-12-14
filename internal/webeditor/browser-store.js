import {GFM, parser} from '@lezer/markdown';

const markdown = parser.configure(GFM);
const encoding = new TextEncoder();
const tables = ['files', 'text', 'events', 'meta'];
let opening;

function scope() {
  return new URL('.', location.href).pathname;
}

function request(operation) {
  return new Promise((resolve, reject) => {
    operation.onsuccess = () => resolve(operation.result);
    operation.onerror = () => reject(operation.error);
  });
}

function database() {
  if (!opening) {
    const operation = indexedDB.open('mu-web-notebook:' + scope(), 1);
    operation.onupgradeneeded = () => {
      const db = operation.result;
      // Keep catalog stamps small: an unchanged note needn't be read on refresh.
      db.createObjectStore('files', {keyPath: 'Path'});
      for (const name of ['text', 'events', 'meta']) db.createObjectStore(name);
    };
    opening = request(operation).then(db => {
      db.onversionchange = () => { db.close(); opening = undefined; };
      db.onclose = () => { opening = undefined; };
      return db;
    }, error => { opening = undefined; throw error; });
  }
  return opening;
}

async function transaction(names, mode, run) {
  const db = await database();
  const tx = db.transaction(names, mode);
  const committed = new Promise((resolve, reject) => {
    tx.oncomplete = resolve;
    tx.onabort = () => reject(tx.error || new Error('Notebook transaction was interrupted.'));
  });
  try {
    const result = await run(tx);
    await committed;
    return result;
  } catch (error) {
    try { tx.abort(); } catch { /* The transaction has already finished. */ }
    await committed.catch(() => {});
    throw error;
  }
}

function fail(code, message) {
  throw Object.assign(new Error(message), {code});
}

function validate(path, note = false) {
  if (typeof path !== 'string' || /[\\:\0]/.test(path) ||
      path.split('/').some(part => !part || part.startsWith('.') || encoding.encode(part).length > 255)) {
    fail('path', 'Choose a visible path inside the notebook.');
  }
  if (note && !/\.md$/i.test(path)) fail('note', 'Choose a Markdown (.md) file.');
  return path;
}

function parentOf(path) { return path.split('/').slice(0, -1).join('/'); }
function inFolder(folder, name) { return folder && folder !== '.' ? folder + '/' + name : name; }

// User destinations only. Sync must still reconstruct legacy paths and conflict copies.
function checkDestination(folder, isFolder = false) {
  if (folder && folder !== '.' && (isFolder || folder.includes('/'))) {
    fail('path', 'Folders can only be created at the library root. Put notes in the root or a top-level folder.');
  }
}

async function metadata(tx, path) {
  validate(path);
  const entry = await request(tx.objectStore('files').get(path));
  if (!entry) fail('missing', path + ' no longer exists in this notebook.');
  return entry;
}

async function requireFolder(tx, folder) {
  if (folder && folder !== '.' && !(await metadata(tx, folder)).Dir) fail('path', 'Choose a folder.');
}

async function bump(tx, key) {
  const meta = tx.objectStore('meta');
  const previous = await request(meta.get(key)) || 0;
  // Same length edits within one millisecond still need different catalog stamps.
  const version = Math.max(previous + 1, Date.now());
  await request(meta.put(version, key));
  return version;
}

const untitled = /^(?:Untitled|未命名笔记)(?: (?:[2-9]|[1-9]\d+))?\.md$/i;

function plainHeading(line) {
  if (!/^#(?: |\t)/.test(line)) return '';
  const heading = markdown.parse(line).topNode.firstChild;
  if (heading?.name !== 'ATXHeading1') return '';
  const pieces = [];
  let offset = 0;
  // Lezer leaves literal text between its markup nodes.
  heading.cursor().iterate(node => {
    if (!/Mark$/.test(node.name) && !['URL', 'LinkTitle', 'LinkLabel'].includes(node.name)) return;
    pieces.push(line.slice(offset, node.from));
    offset = node.to;
    return false;
  });
  return (pieces.join('') + line.slice(offset)).replace(/\s+/g, ' ').trim();
}

function indexed(entry, text = '') {
  const filename = entry.Path.split('/').at(-1);
  const sample = text.slice(0, 2048);
  const [line] = sample.split(/\r\n?|\n/, 1);
  const heading = plainHeading(line);
  const title = untitled.test(filename) ? heading || line.replace(/^#\s*/, '').trim() : '';
  const omitFirst = title || heading && heading === filename.replace(/\.md$/i, '');
  const preview = text === '# ' ? '' : (omitFirst ? sample.slice(line.length) : sample).trim();
  return {...entry, IndexedTitle: title, SearchText: text.toLowerCase(), Preview: preview,
    Excerpt: preview.split(/\n\s*\n/).slice(0, 4).join('\n\n')};
}

function titleFilename(title) {
  const clean = title.replace(/[\p{Cc}/\\:*?"<>|]/gu, '').replace(/^[\s.]+|[\s.]+$/g, '');
  let bytes = 0, count = 0, base = '';
  for (const ch of clean) {
    bytes += encoding.encode(ch).length;
    if (bytes > 120 || ++count > 80) break;
    base += ch;
  }
  if (/^(?:CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\.|$)/i.test(base)) return '';
  return base.replace(/[\s.]+$/, '');
}

async function availableName(files, folder, name, separator, old = '') {
  const stem = name.slice(0, -3), extension = name.slice(-3);
  for (let n = 1; ; n++) {
    const suffix = n === 1 ? '' : separator(n);
    let shortened = stem;
    while (encoding.encode(shortened + suffix + extension).length > 255) {
      shortened = Array.from(shortened).slice(0, -1).join('');
    }
    const path = inFolder(folder, shortened + suffix + extension);
    if (path === old || !await request(files.count(path))) return path;
  }
}

async function writeFile(tx, path, text, isFolder = false) {
  const entry = {Path: path, Dir: isFolder, Size: isFolder ? 0 : encoding.encode(text).length,
    Modified: new Date(await bump(tx, 'Files')).toISOString()};
  await request(tx.objectStore('files').put(entry));
  if (!isFolder) await request(tx.objectStore('text').put(text, path));
  return entry;
}

async function createFile(tx, path, text, isFolder = false) {
  validate(path, !isFolder);
  checkDestination(parentOf(path), isFolder);
  await requireFolder(tx, parentOf(path));
  if (await request(tx.objectStore('files').count(path))) fail('exists', path + ' already exists.');
  return writeFile(tx, path, text, isFolder);
}

async function scan(tx, known = {}) {
  const entries = await request(tx.objectStore('files').getAll());
  const removed = new Set(Object.keys(known));
  const changed = entries.filter(entry => {
    removed.delete(entry.Path);
    const old = known[entry.Path];
    return !old || old.Dir !== entry.Dir || old.Modified !== entry.Modified || old.Size !== entry.Size;
  });
  return {Removed: [...removed], Changed: await Promise.all(changed.map(async entry =>
    indexed(entry, entry.Dir ? '' : await request(tx.objectStore('text').get(entry.Path)))))};
}

async function moveOrRemove(tx, path, to, {sync = false} = {}) {
  const entry = await metadata(tx, path);
  if (path === to) return;
  const files = tx.objectStore('files');
  if (to !== undefined) {
    validate(to, !entry.Dir);
    if (!sync && parentOf(path) !== parentOf(to)) checkDestination(parentOf(to), entry.Dir);
    if (to.startsWith(path + '/')) fail('path', 'A folder cannot move into itself.');
    await requireFolder(tx, parentOf(to));
    if (await request(files.count(to))) fail('exists', to + ' already exists.');
  }
  const entries = [entry];
  if (entry.Dir) {
    // All keys beginning with "path/" sort before "path0".
    entries.push(...await request(files.getAll(IDBKeyRange.bound(path + '/', path + '0', false, true))));
  }
  for (const old of entries) {
    const dest = to === undefined ? undefined : to + old.Path.slice(path.length);
    if (dest !== undefined) await request(files.add({...old, Path: dest}));
    await request(files.delete(old.Path));
    if (old.Dir) continue;
    for (const table of ['text', 'events']) {
      const store = tx.objectStore(table);
      if (dest !== undefined) {
        const value = await request(store.get(old.Path));
        if (value !== undefined) await request(store.add(value, dest));
      }
      await request(store.delete(old.Path));
    }
  }
  await bump(tx, 'Files');
  await bump(tx, 'Timeline');
}

async function updateFile(tx, op, data) {
  const files = tx.objectStore('files');
  const {path, text} = data;
  switch (op) {
    case 'store.importMarkdown': {
      const folder = data.folder || '';
      checkDestination(folder);
      await requireFolder(tx, folder);
      const added = [];
      for (const file of data.files) {
        validate(file.name, true);
        if (file.name.includes('/') || typeof file.text !== 'string') fail('note', 'Choose a Markdown file.');
        const name = await availableName(files, folder, file.name, n => ' (' + n + ')');
        await writeFile(tx, name, file.text);
        added.push(name);
      }
      return added;
    }
    case 'store.mkdir': await createFile(tx, path, '', true); return;
    case 'store.create': await createFile(tx, path, text); return;
    case 'store.untitled': {
      checkDestination(path);
      await requireFolder(tx, path);
      const name = await availableName(files, path, 'Untitled.md', n => ' ' + n);
      return indexed(await writeFile(tx, name, '# '), '# ');
    }
    case 'store.finishTitle': {
      validate(path, true);
      if (!untitled.test(path.split('/').at(-1))) return path;
      const stem = titleFilename(plainHeading(text.split(/\r\n?|\n/, 1)[0]));
      if (!stem) return path;
      // A different tab may have changed the heading since it was saved.
      if (await request(tx.objectStore('text').get(path)) !== text) {
        await metadata(tx, path);
        fail('conflict', 'Another tab changed this note.');
      }
      const name = await availableName(files, parentOf(path), stem + '.md', n => ' ' + n, path);
      await moveOrRemove(tx, path, name);
      return name;
    }
    case 'store.rename': validate(data.to); return moveOrRemove(tx, path, data.to);
    case 'store.delete': return moveOrRemove(tx, path);
    case 'store.save': {
      const entry = await metadata(tx, path);
      if (entry.Dir) fail('note', 'Choose a Markdown file.');
      const previous = await request(tx.objectStore('text').get(path));
      if (previous === text) return entry.Modified;
      if (previous !== data.previous) fail('conflict', 'Another tab changed this note.');
      return (await writeFile(tx, path, text)).Modified;
    }
    default: throw new Error('Unknown browser file operation: ' + op);
  }
}

async function changeEvent(tx, op, data) {
  validate(data.Path, true);
  await metadata(tx, data.Path);
  const store = tx.objectStore('events');
  const events = await request(store.get(data.Path)) || [];
  let event;
  if (op === 'timeline.comment') {
    const {id, quoteStart = 0, quote = '', body, version = 0} = data.Event;
    if (!Number.isSafeInteger(quoteStart) || quoteStart < 0 || !body?.trim() ||
        (!id && (!quoteStart || !quote.trim()))) {
      fail('event', 'Invalid comment.');
    }
    const open = item => item.kind === 'comment' && item.author === 'user' && !item.read && !item.addressed && (item.quote || '') === quote;
    if (id) {
      event = events.find(item => item.id === id);
      if (!event || !open(event) || (event.version || 0) !== version) fail('conflict', '评论已更新或已读，请重新打开。');
      if (event.body === body) return event;
      Object.assign(event, {body, version: version + 1});
      if (quoteStart) event.quoteStart = quoteStart;
    } else {
      if (events.some(item => open(item) && item.quoteStart === quoteStart)) fail('conflict', '此处已有评论，请重新打开。');
      event = {kind: 'comment', author: 'user', id: crypto.randomUUID(), createdAt: new Date().toISOString(), quoteStart, quote, body};
      events.push(event);
    }
  } else if (op === 'timeline.append') {
    const input = data.Event;
    if (!['user', 'agent'].includes(input?.author) ||
        !(input.kind === 'update' || input.kind === 'comment' && input.body?.trim())) {
      fail('event', 'Invalid notebook event.');
    }
    const existing = input.id && events.find(item => item.id === input.id);
    if (existing) return existing;
    event = {...input, id: input.id || crypto.randomUUID(), createdAt: input.createdAt || new Date().toISOString()};
    if (event.kind === 'comment' && event.author === 'agent') {
      const targets = event.settles || (event.replyTo ? [{id:event.replyTo}] : []);
      const users = new Map(events.filter(e => e.kind === 'comment' && e.author === 'user').map(e => [e.id, e]));
      for (const {id, version} of targets) {
        const user = users.get(id);
        if (!user || (event.settles && (user.version || 0) !== version)) fail('event', 'Missing or changed comment.');
        user.addressed = true;
      }
    }
    events.push(event);
    events.sort((a, b) => a.createdAt.localeCompare(b.createdAt) || a.id.localeCompare(b.id));
  } else {
    const update = events.find(item => item.id === data.ID && item.author === 'agent' && item.kind === 'update');
    if (!update) fail('event', 'Update no longer exists.');
    update.reverted = data.Reverted;
    if (update.remote) update.localRevert = true;
  }
  await request(store.put(events, data.Path));
  await bump(tx, 'Timeline');
  return event;
}

async function ensureParents(tx, path) {
  const files = tx.objectStore('files');
  let prefix = '';
  for (const part of path.split('/').slice(0, -1)) {
    prefix = inFolder(prefix, part);
    const parent = await request(files.get(prefix));
    if (parent && !parent.Dir) fail('conflict', 'A file blocks the folder ' + prefix + '.');
    if (!parent) await writeFile(tx, prefix, '', true);
  }
}

async function applyRemote(tx, {path, previous, text}) {
  validate(path, true);
  if ((previous !== null && typeof previous !== 'string') || (text !== null && typeof text !== 'string')) {
    fail('note', 'Expected Markdown text or a deletion.');
  }
  const files = tx.objectStore('files');
  const entry = await request(files.get(path));
  if (entry?.Dir) fail('conflict', 'A folder already uses this note path.');
  const current = entry ? await request(tx.objectStore('text').get(path)) : null;
  if (current !== previous) fail('conflict', 'The note changed while syncing.');
  if (current === text) return;
  if (text === null) return moveOrRemove(tx, path);
  if (!entry) await ensureParents(tx, path);
  await writeFile(tx, path, text);
}

async function state(tx) {
  const meta = tx.objectStore('meta');
  const [files, timeline] = await Promise.all(['Files', 'Timeline'].map(key => request(meta.get(key))));
  return {Cloud: {Connected: false}, Files: files || 0, Timeline: timeline || 0};
}

export async function browserRPC(op, data = {}) {
  switch (op) {
    case 'sync.get':
      return transaction(['meta'], 'readonly', tx => request(tx.objectStore('meta').get('sync:' + data.key)));
    case 'sync.list':
      return transaction(['meta'], 'readonly', async tx => {
        const store = tx.objectStore('meta'), prefix = 'sync:' + data.prefix;
        const keys = (await request(store.getAllKeys(IDBKeyRange.lowerBound(prefix)))).filter(key => key.startsWith(prefix));
        return Object.fromEntries(await Promise.all(keys.map(async key =>
          [key.slice(prefix.length), await request(store.get(key))])));
      });
    case 'sync.files':
      return transaction(['files'], 'readonly', async tx =>
        (await request(tx.objectStore('files').getAll())).filter(file => !file.Dir));
    case 'sync.set':
      return transaction(['meta'], 'readwrite', tx => {
        const store = tx.objectStore('meta'), key = 'sync:' + data.key;
        return request(data.value == null ? store.delete(key) : store.put(data.value, key));
      });
    case 'sync.updates':
      validate(data.path, true);
      return transaction(tables, 'readwrite', async tx => {
        const meta = tx.objectStore('meta');
        const connection = await request(meta.get('sync:connection'));
        const base = await request(meta.get('sync:base:' + data.workspace + ':' + data.path));
        if (connection?.Workspace !== data.workspace || base !== data.base) fail('conflict', 'Sync again before reviewing changes.');
        await metadata(tx, data.path);
        const store = tx.objectStore('events');
        const current = await request(store.get(data.path)) || [];
        // Only replace previously downloaded updates. Keep local comments and undo decisions.
        const merged = new Map(current.filter(e => !e.remote).map(e => [e.id, e]));
        const overrides = new Map(current.filter(e => e.remote && e.localRevert).map(e => [e.id, e.reverted]));
        for (const e of data.events) {
          if (merged.has(e.id)) continue;
          const update = {id:e.id, createdAt:e.createdAt, kind:e.kind, author:e.author, summary:e.summary,
            before:e.before, after:e.after, remote:true, reverted:!!e.reverted};
          if (overrides.has(e.id)) Object.assign(update, {localRevert:true, reverted:overrides.get(e.id)});
          merged.set(e.id, update);
        }
        const events = [...merged.values()].sort((a,b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
        await request(store.put(events, data.path));
        await bump(tx, 'Timeline');
      });
    case 'sync.apply': return transaction(tables, 'readwrite', tx => applyRemote(tx, data));
    case 'sync.rename':
      validate(data.path, true);
      validate(data.to, true);
      return transaction(tables, 'readwrite', async tx => {
        if ((await metadata(tx, data.path)).Dir) fail('note', 'Choose a Markdown file.');
        await ensureParents(tx, data.to);
        await moveOrRemove(tx, data.path, data.to, {sync:true});
      });
    case 'workspace.open':
      return transaction(['meta'], 'readonly', async tx => ({
        Directory: scope() + 'Browser notebook', Platform: 'web', State: await state(tx),
        Session: await request(tx.objectStore('meta').get('session')) || {current: '', order: 1},
      }));
    case 'workspace.poll': return transaction(['meta'], 'readonly', state);
    case 'workspace.saveSession':
      return transaction(['meta'], 'readwrite', tx => request(tx.objectStore('meta').put(data, 'session')));
    case 'workspace.edit':
    case 'cloud.sync':
    // Browser moves/deletes already update timelines in the same transaction.
    case 'timeline.rename':
    case 'timeline.delete': return;
    case 'timeline.events':
      validate(data.Path, true);
      return transaction(['events'], 'readonly', async tx => await request(tx.objectStore('events').get(data.Path)) || []);
    case 'timeline.comment':
    case 'timeline.append':
    case 'timeline.revert': return transaction(tables, 'readwrite', tx => changeEvent(tx, op, data));
    case 'store.scan': return transaction(['files', 'text'], 'readonly', tx => scan(tx, data.known));
    case 'store.notePath':
    case 'store.read':
      validate(data.path, true);
      return transaction(['text'], 'readonly', async tx => {
        const store = tx.objectStore('text');
        if (op === 'store.notePath' && await request(store.count(data.path))) return data.path;
        if (op === 'store.read') {
          const text = await request(store.get(data.path));
          if (text !== undefined) return text;
        }
        fail('missing', data.path + ' no longer exists in this notebook.');
      });
    default:
      if (op.startsWith('store.')) return transaction(tables, 'readwrite', tx => updateFile(tx, op, data));
      throw new Error('Unknown browser workspace operation: ' + op);
  }
}
