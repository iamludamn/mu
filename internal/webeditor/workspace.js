export const browserNotebook = !!globalThis.document?.documentElement.hasAttribute('data-mu-browser');
let browserWorkspace;

async function openBrowserWorkspace() {
  const [{browserRPC}, {createBrowserSync}] = await Promise.all([
    import('./browser-store.js'), import('./browser-sync.js'),
  ]);
  const sync = createBrowserSync(browserRPC);
  const backgroundSync = () => { void sync.sync().catch(() => {}); }; // Status is shown in Cloud sync.
  let timer;
  setInterval(backgroundSync, 30000);
  window.addEventListener('online', backgroundSync);
  document.addEventListener('visibilitychange', () => { if (!document.hidden) backgroundSync(); });
  return async (op, data, signal) => {
    if (op === 'workspace.reveal') return sync.waitReveal(data, signal);
    if (op === 'cloud.connect') return sync.connect(data);
    if (op === 'cloud.disconnect') return sync.disconnect();
    if (op === 'cloud.share') return sync.share(data.path);
    if (op === 'cloud.sync') return sync.sync();
    if (op === 'timeline.events' && data.Updates) {
      try { await sync.updates(data.Path); }
      catch (error) { if (data.Updates === 'verify') throw error; } // Offline review uses cached events.
    }
    const result = await browserRPC(op, data);
    if (['store.save', 'store.create', 'store.importMarkdown', 'store.delete', 'store.rename', 'store.finishTitle'].includes(op)) {
      clearTimeout(timer);
      timer = setTimeout(backgroundSync, 1500);
    }
    if (op === 'workspace.open') result.State.Cloud = await sync.status();
    if (op === 'workspace.poll') result.Cloud = await sync.status();
    return result;
  };
}

export async function rpc(op, data = {}, signal) {
  if (browserNotebook) {
    browserWorkspace ||= openBrowserWorkspace();
    return (await browserWorkspace)(op, data, signal);
  }
  const response = await fetch('rpc', {
    method: 'POST', signal, headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({Op: op, Data: data}),
  });
  if (!response.ok) throw new Error('Workspace unavailable (' + response.status + ')');
  const reply = await response.json();
  if (reply.Error) throw Object.assign(new Error(reply.Error.Message), {code: reply.Error.Code});
  return reply.Data;
}

export function relativeFile(note, ref) {
  if (!ref || /^[a-z][\w+.-]*:|^[\\/]/i.test(ref)) return '';
  const parts = note.split('/').slice(0, -1);
  for (const segment of ref.split('/')) {
    if (segment === '..') {
      if (!parts.length) return '';
      parts.pop();
    } else if (segment && segment !== '.') parts.push(segment);
  }
  return parts.join('/');
}

export function imageURL(note, ref) {
  if (/^data:image\/(?:png|jpeg|gif|webp);base64,/i.test(ref)) return ref;
  if (browserNotebook) {
    return /^https?:\/\//i.test(ref) ? ref : '';
  }
  if (/^https?:\/\//i.test(ref)) return 'image?url=' + encodeURIComponent(ref);
  try { ref = decodeURIComponent(ref); } catch { return ''; }
  const path = relativeFile(note, ref);
  return path ? 'attachment?path=' + encodeURIComponent(path) : '';
}

// CodeMirror counts UTF-16 offsets and represents each line break as one unit.
// Keep original on-disk separators, including those in mixed-ending files.
export class LineEndings {
  constructor(raw) {
    this.breaks = raw.match(/\r\n|\r|\n/g) || [];
    this.preferred = this.breaks[0] || '\n';
  }
  apply(update) {
    const edits = [];
    update.changes.iterChanges((from, to, _a, _b, inserted) => {
      const line = update.startState.doc.lineAt(from).number - 1;
      const count = update.startState.doc.lineAt(to).number - line - 1;
      if (count || inserted.lines > 1) edits.push({line, count, added: inserted.lines - 1});
    });
    for (const {line, count, added} of edits.reverse()) {
      const fill = this.breaks[line] || this.breaks[line - 1] || this.preferred;
      this.breaks = this.breaks.slice(0, line).concat(Array(added).fill(fill), this.breaks.slice(line + count));
    }
  }
  stringify(doc) {
    if (this.preferred === '\n' && !this.breaks.some(s => s !== '\n')) return doc.toString();
    let i = 0;
    return doc.toString().replace(/\n/g, () => this.breaks[i++] || this.preferred);
  }
}

export class Catalog {
  entries = new Map();
  allEntries = [];
  folders = [];
  async refresh() {
    const known = Object.fromEntries(Array.from(this.entries, ([path, e]) =>
      [path, {Modified: e.Modified, Size: e.Size, Dir: e.Dir}]));
    const delta = await rpc('store.scan', {known});
    for (const path of delta.Removed || []) this.entries.delete(path);
    for (const entry of delta.Changed || []) {
      entry.Title = entry.IndexedTitle || entry.Path.split('/').pop().replace(/\.md$/i, '');
      this.entries.set(entry.Path, entry);
    }
    if (delta.Removed?.length || delta.Changed?.length) {
      const all = [...this.entries.values()];
      this.allEntries = all.filter(e => !e.Dir);
      this.folders = all.filter(e => e.Dir).map(e => e.Path).sort();
    }
    return delta;
  }
}

export function startupGeometry() {
  const overlay = navigator.windowControlsOverlay;
  if (!overlay) return;
  const update = () => {
    const area = overlay.getTitlebarAreaRect();
    const visible = overlay.visible && area.height > 0;
    const css = document.documentElement.style;
    css.setProperty('--mygo-titlebar-height', (visible ? area.height : 0) + 'px');
    css.setProperty('--mygo-titlebar-inset-left', (visible ? area.x : 0) + 'px');
    css.setProperty('--mygo-titlebar-inset-right', (visible ? Math.max(0, innerWidth - area.right) : 0) + 'px');
    document.documentElement.toggleAttribute('data-window-controls', visible);
  };
  update();
  overlay.addEventListener('geometrychange', update);
}
