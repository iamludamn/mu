import {EditorView} from '@codemirror/view';
import {undo, redo, selectAll} from '@codemirror/commands';
import {hasRelativeLinks, parentFolder, remapPins} from './library-model.js';
import {createShell} from './shell.js';
import {createCollaboration} from './collaboration.js';
import {NoteEditor} from './editor.js';
import {formatCJKSpacing, insertTable} from './markdown.js';
import {browserNotebook, Catalog, rpc, imageURL, relativeFile, startupGeometry} from './workspace.js';
import {downloadMarkdown, importMarkdownFiles} from './browser-markdown.js';
import {portableMarkdown} from './portable-markdown.js';
import {createRecovery} from './recovery.js';
import {previewImage} from './pictures.js';
import {playSound, prepareSound} from './sound.js';
import {followCitations} from './reveal.js';
import {openBrowserSpace} from './browser-space.js';

async function start() {
  if (browserNotebook && !globalThis.isSecureContext) {
    throw Error('Open Mu over HTTPS or on localhost to use browser storage and cloud sync.');
  }
  // A browser tab can use either IndexedDB or the desktop workspace service.
  // Keep presentation and navigation independent of the storage backend.
  const browserView = browserNotebook || (!window.muDesktop && location.search !== '?native');
  document.documentElement.toggleAttribute('data-browser-view', browserView);
  if (!browserView) startupGeometry();
  const linkedPath = key => new URLSearchParams(location.hash.slice(1)).get(key);
  // A server review must not open the local editor or its private timeline.
  const reviewTarget = () => {
    if (!browserNotebook) return;
    const spaceId = linkedPath('space');
    if (spaceId !== null) return {spaceId};
    if (linkedPath('review') === '1') return {path:linkedPath('note') || ''};
  };
  const target = reviewTarget();
  if (target) return openBrowserSpace(target);
  const boot = await rpc('workspace.open');
  const recovery = await createRecovery(boot.Directory, rpc, globalThis, {beacon:!browserNotebook});
  const recovered = await recovery.restore();
  const session = {...boot.Session};
  // An additional desktop window starts in the library without changing the saved session.
  if (window.muDesktop && location.hash === '#library') session.home = true;
  // Retire old browser preferences without resetting the rest of the workspace.
  delete session.appearance;
  delete session.list;
  const catalog = new Catalog();
  await catalog.refresh();
  const noteHash = path => path ? '#note=' + encodeURIComponent(path) : '#library';
  const linkedFolder = () => {
    const folder = linkedPath('folder');
    return catalog.entries.get(folder)?.Dir ? folder : '';
  };
  let initialFolder = '';
  if (browserView && location.hash) {
    const path = linkedPath('note');
    if (browserNotebook && path && !catalog.entries.has(path) && boot.State.Cloud.Connected) {
      try { await rpc('cloud.sync'); await catalog.refresh(); }
      catch (error) { recovered.push(error.message); }
    }
    session.home = !path || !catalog.entries.has(path) || catalog.entries.get(path).Dir;
    initialFolder = session.home ? linkedFolder() : parentFolder(path);
    if (!session.home) session.current = path;
    else if (path) recovered.push('Note not found in this browser notebook: ' + path);
  }
  function reconcileLibrary() {
    if (session.pinned) session.pinned = session.pinned.filter(path => catalog.entries.has(path));
    while (model.folder && !catalog.entries.get(model.folder)?.Dir) model.folder = parentFolder(model.folder);
  }
  const initialText = !session.home && session.current && catalog.entries.has(session.current)
    ? await rpc('store.read', {path:session.current}) : undefined;
  const model = {session, home: true, current: '', folder: initialFolder, query: '', collabOpen: false, reviewing: false,
    unreadAgent: false, rootName: boot.Directory.split('/').filter(Boolean).at(-1) || '/', headings: []};
  let note, collab, timer, frozen = '', lastContext = '', seq = 0;
  let fileRevision = boot.State.Files, navigation = Promise.resolve(), busy = false;
  let settingsWrite = Promise.resolve(), lastSettings = JSON.stringify(session);
  reconcileLibrary();
  const client = crypto.randomUUID();
  const root = document.getElementById('mu');

  const follow = browserView && followCitations(rpc, () => {
    if (boot.State.Cloud.Connected && !model.home && !model.reviewing && !model.conflict && note?.canReload) return note;
  }, (from, length) => collab.reveal(from, length));
  const actions = {
    open: path => navigate(() => openNote(path)), home: () => navigate(goHome),
    newNote: () => navigate(async () => {
      await finish();
      const parent = model.home ? model.folder : note.path.split('/').slice(0,-1).join('/');
      const entry = await rpc('store.untitled', {path: parent || '.'});
      await catalog.refresh();
      model.query = '';
      bind(entry.Path, '# ');
      await updateSession();
    }),
    search(query, folder) {
      Object.assign(model, {query, folder});
      if (model.home) updateRoute('pushState');
      render();
    },
    async setSession(patch) {
      if (patch.sidebarOpen && model.collabOpen) collab.toggle(false);
      Object.assign(session, patch);
      if (patch.keySound) { prepareSound(patch.keySound); playSound(patch.keySound); }
      render();
      await updateSession();
    },
    newFolder: path => navigate(async () => {
      await rpc('store.mkdir', {path});
      await catalog.refresh();
      model.folder = path; model.query = '';
      render();
    }),
    async move(path, to) {
      if (!catalog.entries.get(path)?.Dir) {
        const text = await rpc('store.read', {path});
        if (hasRelativeLinks(text)) return shell.confirmMove(path, to);
      }
      return actions.rename(path, to);
    },
    rename: (path, to) => navigate(async () => {
      await save();
      await rpc('store.rename', {path,to});
      const under = file => file === path || file.startsWith(path + '/');
      if (note && under(note.path)) note.path = to + note.path.slice(path.length);
      if (under(model.current)) model.current = to + model.current.slice(path.length);
      session.pinned = remapPins(session.pinned, path, to);
      if (under(model.folder)) model.folder = to + model.folder.slice(path.length);
      await rpc('timeline.rename', {Path:path,To:to});
      await catalog.refresh(); collab.noteChanged(); render(); await updateSession();
    }),
    remove: path => navigate(async () => {
      await save();
      await rpc('store.delete', {path});
      if (note && (note.path === path || note.path.startsWith(path + '/'))) unbind();
      if (model.folder === path || model.folder.startsWith(path + '/')) model.folder = parentFolder(path);
      if (model.current === path || model.current.startsWith(path + '/')) model.current = '';
      session.pinned = remapPins(session.pinned, path);
      await rpc('timeline.delete', {Path:path});
      await catalog.refresh(); render(); await updateSession();
    }),
    async shareLink() {
      // Only make the editor inert for the local save and title rename.
      const draft = await navigate(async () => {
        await finish();
        if (!note || model.home || model.conflict) throw Error('Open a saved note to share it.');
        await editContext(true);
        return note;
      });
      const {path, baseline} = draft;
      const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(baseline));
      const revision = Array.from(new Uint8Array(bytes), b => b.toString(16).padStart(2, '0')).join('');
      const remote = await rpc('cloud.share', {path});
      if (remote.revision !== revision || note !== draft || draft.dirty || draft.path !== path ||
          draft.baseline !== baseline || model.home || model.conflict) {
        await refreshWorkspace();
        throw Error('The note changed while syncing. Check the latest version and share again.');
      }
      // The fragment opens the live note. Keep titles readable while escaping
      // separators, whitespace and punctuation that would break a pasted URL.
      const name = path.replace(/[^\p{L}\p{N}._~/-]/gu, ch =>
        encodeURIComponent(ch).replace(/[!'()*]/g, c => '%' + c.charCodeAt(0).toString(16).toUpperCase()));
      return remote.endpoint + '/app/#note=' + name;
    },
    noteLocation: () => browserNotebook
      ? new URL(noteHash(note.path), location.href).href : rpc('store.notePath', {path:note.path}),
    jump(line) {
      if (!note || line < 1 || line > note.view.state.doc.lines) return;
      note.view.dispatch({effects:EditorView.scrollIntoView(note.view.state.doc.line(line).from, {y:'start'})});
      if (shell.slideOver()) {
        void actions.setSession({sidebarOpen:false}).catch(report);
      }
    },
    outlineLine(jumpLine) {
      if (!note) return 1;
      const view = note.view;
      // CodeMirror's line heights are in screen pixels, scrollTop is unscaled.
      // Use its reading anchor just inside the viewport, past jump margins.
      const {scrollDOM, state} = view;
      const y = scrollDOM.scrollTop * view.scaleY + 12 - view.documentPadding.top;
      // CodeMirror includes both edges. At a shared edge select the line
      // starting at the anchor, not the one ending there.
      const block = view.lineBlockAtHeight(Math.max(0, y));
      const pos = block.bottom === y && block.to < state.doc.length ? block.to + 1 : block.from;
      const first = state.doc.lineAt(pos).number;
      // The last few headings cannot all reach the top. Respect an explicit
      // jump there, including when the entire note already fits the window.
      const limit = scrollDOM.scrollHeight - scrollDOM.clientHeight;
      if (limit - scrollDOM.scrollTop <= 1) {
        if (jumpLine >= first) return jumpLine;
        if (limit > 1) return state.doc.lines;
      }
      return first;
    },
    cloud: () => collab.openCloud(), toggleCollab: () => collab.toggle(),
    palette: () => shell.openPalette(), insertTable: () => note && insertTable(note.view),
    formatCJK: () => note && formatCJKSpacing(note.view),
    imageURL,
    async prepareMarkdown(progress) {
      const current = note;
      if (!current) throw Error('Open a note to export it.');
      await Promise.all(Array.from(current.pastes, marker => marker.done));
      if (current !== note) throw Error('The active note changed. Try again.');
      return {path:current.path, output:await portableMarkdown(current.text(), {progress})};
    },
    saveCopy: name => navigate(async () => {
      if (!note) return;
      if (!name) return shell.saveCopy();
      await rpc('store.create', {path:name, text:note.text()});
      recovery.clear(note);
      await catalog.refresh();
      bind(name, await rpc('store.read', {path:name}));
      await updateSession();
    }),
    discardDraft: () => navigate(async () => {
      if (!note) return;
      const draft = note, path = draft.path;
      try { bind(path, await rpc('store.read', {path})); }
      catch (error) { if (error.code !== 'missing') throw error; unbind(); }
      recovery.clear(draft);
      await catalog.refresh(); render(); await updateSession();
    }),
    retry: () => save(),
  };
  if (window.muDesktop) {
    actions.openBrowser = () => navigate(async () => {
      if (model.home) return window.muDesktop.openBrowser('folder', model.folder);
      await finish();
      if (!note || model.conflict) throw Error('Save the note before opening it in a browser.');
      await window.muDesktop.openBrowser('note', note.path);
    });
  }
  if (browserNotebook) {
    actions.importMarkdown = (files, folder) => navigate(async () => {
      await finish();
      const paths = await importMarkdownFiles(files, folder, rpc);
      await catalog.refresh();
      if (paths.length === 1) await openNote(paths[0]);
      else { model.folder = folder || ''; model.query = ''; await goHome(); }
    });
    actions.exportMarkdown = async path => {
      const current = note?.path === path ? note : null;
      if (current) await Promise.all(Array.from(current.pastes, marker => marker.done));
      downloadMarkdown(path, current ? current.text() : await rpc('store.read', {path}));
    };
  }
  const shell = createShell(root, actions);
  function report(error) { shell.showError(error); }
  function attempt(operation) { return Promise.resolve().then(operation).catch(report); }

  function render() {
    const {allEntries, folders} = catalog;
    shell.render({...model, allEntries, folders, cloud:boot.State.Cloud});
  }
  function updateSession() {
    session.current = model.current;
    session.home = model.home;
    const snapshot = JSON.stringify(session);
    settingsWrite = settingsWrite.catch(() => {}).then(async () => {
      if (snapshot === lastSettings) return;
      await rpc('workspace.saveSession', JSON.parse(snapshot));
      lastSettings = snapshot;
    });
    return settingsWrite;
  }
  function editContext(heartbeat = false) {
    if (follow) follow();
    const edit = {Path:note?.path || '', Dirty:!!note?.dirty, Frozen:frozen};
    const key = JSON.stringify(edit);
    if (!heartbeat && key === lastContext) return;
    lastContext = key;
    return rpc('workspace.edit', {...edit, Client:client, Seq:++seq}).catch(() => { lastContext = ''; });
  }
  function updateRoute(method) {
    if (!browserView) return;
    const hash = model.home && model.folder ? '#folder=' + encodeURIComponent(model.folder)
      : noteHash(model.home ? '' : model.current);
    document.title = model.home ? 'Mu' : model.current.split('/').pop().replace(/\.md$/i, '') + ' · Mu';
    if (location.hash !== hash) history[method](null, '', hash);
  }
  function navigate(operation, method = 'pushState') {
    const task = navigation.then(async () => {
      const previous = note, wasHome = model.home;
      busy = true;
      shell.editorParent.inert = true;
      try {
        const value = await operation();
        updateRoute(method);
        return value;
      }
      finally {
        shell.editorParent.inert = false; busy = false;
        if (!model.home && !document.querySelector('dialog[open]') &&
            (wasHome || note !== previous || document.activeElement === document.body)) note?.view.focus();
      }
    });
    navigation = task.catch(() => {});
    return task;
  }
  function unbind() {
    clearTimeout(timer);
    note?.view.destroy(); note = undefined;
    model.current = ''; model.title = ''; model.headings = []; model.home = true; model.conflict = false;
    shell.clearError(); collab.noteChanged(); editContext();
  }
  function bind(path, raw) {
    clearTimeout(timer);
    note?.view.destroy();
    model.current = path; model.home = false; model.title = ''; model.conflict = false;
    note = new NoteEditor(shell.editorParent, path, raw, {
      sound:() => session.keySound, changed, report, openImage:(src, location) => previewImage(src, location, note?.view),
      openLink: ref => attempt(() => openLink(ref)),
      outlineChanged(draft, headings) {
        if (draft !== note || model.home || model.headings === headings) return;
        model.headings = headings;
        render();
      },
    });
    model.headings = note.headings();
    shell.clearError();
    collab.noteChanged(); render(); editContext();
    note.view.focus();
  }
  function applyRemote(draft, text) {
    const changes = draft.applyRemote(text);
    draft.pendingReload = false;
    model.headings = draft.headings();
    collab.noteUpdated(changes);
  }
  function changed(draft) {
    if (draft !== note) return;
    clearTimeout(timer); editContext();
    // Keep document parsing, library refreshes, and disk I/O off the input path.
    timer = setTimeout(() => void attempt(async () => {
      await save();
      if (draft === note && draft.view.state.doc.lineAt(draft.view.state.selection.main.head).number > 1) {
        await finalizeTitle(draft);
      }
    }), 500);
  }
  async function save() {
    clearTimeout(timer);
    if (!note) return;
    const draft = note;
    const edited = draft.dirty;
    try {
      await draft.naming;
      if (model.conflict && draft.text() === draft.baseline) {
        // Undoing the entire local change resolves a conflict by returning to
        // the current file. It may have been edited or removed by another app.
        const snapshot = draft.view.state.doc;
        let disk;
        try { disk = await rpc('store.read', {path:draft.path}); }
        catch (error) { if (error.code !== 'missing') throw error; }
        if (draft === note && snapshot === draft.view.state.doc) {
          recovery.clear(draft);
          if (disk === undefined) unbind();
          else {
            applyRemote(draft, disk);
            model.conflict = false;
            shell.clearError();
          }
          render(); editContext();
          await updateSession();
          return;
        }
      }
      await draft.flush();
      if (!draft.dirty) recovery.clear(draft);
    }
    catch (error) {
      if (error.code === 'conflict' || error.code === 'missing') {
        model.conflict = error; render();
      }
      throw error;
    }
    const conflicted = model.conflict;
    model.conflict = false; editContext();
    if (conflicted) shell.clearError();
    if (note === draft && (edited || conflicted)) {
      model.headings = draft.headings();
      render();
    }
  }
  async function finish() {
    await save();
    if (note) await finalizeTitle(note);
  }
  function finalizeTitle(draft) {
    if (!/(?:^|\/)(?:Untitled|未命名笔记)(?: [0-9]+)?\.md$/i.test(draft.path)) return;
    draft.naming ||= (async () => {
      const old = draft.path;
      const path = await rpc('store.finishTitle', {path:old, text:draft.baseline});
      if (path === old) return;
      session.pinned = remapPins(session.pinned, old, path);
      draft.path = path;
      if (note === draft) model.current = path;
      if (browserView && location.hash === noteHash(old)) updateRoute('replaceState');
      await rpc('timeline.rename', {Path:old,To:path});
      await catalog.refresh(); collab.refresh(); render(); editContext();
      await updateSession();
    })().finally(() => { draft.naming = null; });
    return draft.naming;
  }
  async function openNote(path) {
    const previous = note?.path;
    await finish();
    if (path === previous) path = note.path;
    const text = await rpc('store.read', {path});
    bind(path, text); await updateSession();
  }
  async function goHome() {
    await finish(); note?.outline.destroy(); model.home = true; model.title = '';
    collab.noteChanged();
    await catalog.refresh(); render(); await updateSession();
  }
  async function openLink(ref) {
    if (/^(?:https?:\/\/|mailto:)/i.test(ref)) { window.open(ref, '_blank', 'noopener,noreferrer'); return; }
    if (!note) return;
    const [file, fragment] = ref.split('#');
    if (file) {
      const path = relativeFile(note.path, decodeURIComponent(file));
      if (!path) throw Error('Invalid note path');
      await actions.open(path);
    }
    if (fragment) {
      const slug = decodeURIComponent(fragment);
      const draft = note;
      const headings = await draft.outline.whenReady();
      if (!headings || draft !== note || model.home) return;
      const h = headings.find(h => h.title.toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s+/g, '-') === slug);
      if (h) actions.jump(h.line);
    }
  }
  collab = createCollaboration({rpc, refreshWorkspace, path:() => !model.home && note ? note.path : '',
    editor:() => model.home ? null : note?.view, rawText:() => note.text(), editorParent:shell.editorParent, flush:browserNotebook ? finish : save, report,
    restoreSnapshot:raw => note.restoreSnapshot(raw),
    freeze:id => { frozen = id; model.reviewing = !!id; editContext(); render(); },
    onUnread:unread => { if (unread !== model.unreadAgent) { model.unreadAgent = unread; render(); } },
    onToggle:open => {
      model.collabOpen = open;
      if (open && session.sidebarOpen) { session.sidebarOpen = false; void attempt(updateSession); }
      if (open) shell.closePopup();
      render();
    }});
  shell.timelineParent.append(collab.panel);
  collab.update(boot.State);
  if (initialText !== undefined) {
    bind(session.current, initialText);
  } else {
    model.current = catalog.entries.has(session.current) ? session.current : '';
    if (!session.current && !session.home) session.order = 1;
    render();
  }
  prepareSound(session.keySound);
  if (browserNotebook) {
    void rpc('cloud.sync').catch(() => {}); // Use cached notes while the cloud is offline.
    navigator.serviceWorker?.register('./sw.js').catch(() => {});
  }
  if (browserView) {
    updateRoute('replaceState');
    window.addEventListener('hashchange', () => {
      if (reviewTarget()) {
        void finish().then(() => location.reload()).catch(error => { updateRoute('replaceState'); report(error); });
        return;
      }
      const target = linkedPath('note');
      void navigate(async () => {
        if (!target) {
          model.folder = linkedFolder();
          model.query = '';
          return goHome();
        }
        await catalog.refresh();
        if (catalog.entries.has(target) && !catalog.entries.get(target).Dir) return openNote(target);
        await goHome();
        report('Note not found in this browser notebook: ' + target);
      }, 'replaceState').catch(error => { updateRoute('replaceState'); report(error); });
    });
  }
  if (recovered.length) shell.showError(recovered.join('\n'));
  // A manual sync must see a fresh snapshot even if a background scan is in progress.
  let refresh = Promise.resolve();
  function refreshWorkspace() {
    refresh = refresh.catch(() => {}).then(poll);
    return refresh;
  }
  function canReload(draft) {
    return !busy && !model.home && !model.conflict && !frozen && draft === note &&
      draft?.pendingReload && draft.canReload;
  }
  async function poll() {
    const state = await rpc('workspace.poll');
    boot.State.Cloud = state.Cloud;
    shell.updateCloud(state.Cloud);
    collab.update(state);
    if (busy) return;
    editContext(true);
    if (state.Files === fileRevision && !canReload(note)) return;
    const delta = await catalog.refresh();
    // The catalog consumes this delta even if composition, a save or a
    // navigation overlaps the read. Retry against the latest disk version.
    if (note && delta.Changed?.some(e => e.Path === note.path)) note.pendingReload = true;
    if (busy) return;
    if (delta.Removed?.length) {
      reconcileLibrary();
      await updateSession();
    }
    const draft = note;
    if (draft && !model.home && !draft.dirty && !draft.naming) {
      if (delta.Removed?.includes(draft.path)) { unbind(); await updateSession(); }
      else if (canReload(draft)) {
        const {path, baseline} = draft;
        const text = await rpc('store.read', {path});
        if (canReload(draft) && draft.path === path && draft.baseline === baseline) {
          if (text !== baseline) applyRemote(draft, text);
          else draft.pendingReload = false;
        }
      }
    }
    if (delta.Removed?.length) updateRoute('replaceState');
    fileRevision = state.Files;
    render();
  }
  async function watch() {
    try { if (!busy) await refreshWorkspace(); } catch (error) { report(error); }
    setTimeout(watch, 1500);
  }
  setTimeout(watch, 1500);
  window.muAdjustZoom = step => attempt(() => actions.setSession({zoomStep:step ? Math.min(5,Math.max(-3,(session.zoomStep || 0)+step)) : 0}));
  window.muCloudConnected = () => !!boot.State.Cloud.Connected;
  window.muFinishWindow = window.muFinishEditing = async () => {
    try {
      // Flush pending contenteditable mutations (including an active IME commit)
      // before Electron acknowledges a native close.
      await navigate(async () => {
        if (note?.view.composing) note.view.contentDOM.blur();
        await new Promise(resolve => setTimeout(resolve, 0));
        await finish(); await updateSession();
      });
      return '';
    } catch (error) { report(error); return error.message; }
  };
  window.addEventListener('beforeunload', event => {
    if (note?.dirty && !recovery.preserve(note)) { event.preventDefault(); event.returnValue = true; }
  });
  window.addEventListener('pagehide', () => { if (note?.dirty) recovery.preserve(note); });
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) {
      void attempt(refreshWorkspace);
    } else {
      if (note?.dirty) recovery.preserve(note);
      void attempt(save);
    }
  });
  window.addEventListener('blur', () => void attempt(save));
  window.muMenuAction = action => {
    if (action === 'browser' && actions.openBrowser) {
      if (!document.querySelector('dialog[open]')) void attempt(actions.openBrowser);
      return;
    }
    if (action === 'new') { void attempt(() => actions.newNote()); return; }
    if (action === 'save') { void attempt(() => navigate(finish)); return; }
    if (note?.view.hasFocus && {undo,redo,selectAll}[action]) { ({undo,redo,selectAll})[action](note.view); return; }
    document.execCommand(action);
  };
  document.addEventListener('keydown', event => {
    if (!(event.metaKey || event.ctrlKey) || event.altKey || event.isComposing) return;
    const key = event.key.toLowerCase();
    if (key === 'k' && !event.shiftKey) shell.openPalette();
    else if (key === 'b' && event.shiftKey && actions.openBrowser) window.muMenuAction('browser');
    else if (key === 's' && !event.shiftKey) window.muMenuAction('save');
    else if (key === 'n' && event.shiftKey && model.home && !document.querySelector('dialog[open]')) shell.newFolder();
    else if (key === 'n' && !event.shiftKey) window.muMenuAction('new');
    else if (key === '[' && !event.shiftKey && !browserView) {
      if (model.home) actions.search('', parentFolder(model.folder));
      else void attempt(actions.home);
    }
    else if (key === '\\' && !event.shiftKey && !model.home) actions.toggleCollab();
    else if (key === 'm' && event.shiftKey && !model.home) collab.comment();
    else if (key === 'o' && event.shiftKey) void attempt(() => actions.setSession({sidebarOpen:!session.sidebarOpen}));
    else return;
    event.preventDefault(); event.stopPropagation();
  }, true);
  document.addEventListener('keydown', event => {
    if (event.key !== 'Escape' || event.isComposing || event.keyCode === 229 || event.defaultPrevented || document.querySelector('dialog[open]')) return;
    if (model.collabOpen) collab.toggle(false);
    else if (model.home && model.folder && !model.query && !event.target.matches('input')) actions.search('', parentFolder(model.folder));
    else if (!model.home && session.sidebarOpen) void attempt(() => actions.setSession({sidebarOpen:false}));
  });
}
start().catch(error => {
  const message = document.createElement('p');
  message.className = 'mu-startup-error';
  message.setAttribute('role', 'alert');
  message.textContent = 'Mu could not open this workspace. ' + error.message;
  document.getElementById('mu').replaceWith(message);
});
