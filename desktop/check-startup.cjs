'use strict';

const assert = require('node:assert/strict');
const { app, BrowserWindow, Menu, clipboard, nativeTheme, screen } = require('electron');
const { createHash } = require('node:crypto');
const { readFileSync, realpathSync, writeFileSync } = require('node:fs');
const { tmpdir } = require('node:os');
const { setTimeout: delay } = require('node:timers/promises');
const path = require('node:path');
const { startWorkspace, workspaceDir } = require('./helper.cjs');

// A hidden window still gets Chromium compositor frames for the CodeMirror editor.
// The activation policy keeps the process out of the Dock and prevents focus.
async function checkStartup({ createEditor, setMenu, closeEditor, quitEditors }) {
  app.setActivationPolicy('prohibited');
  const home = process.env.MU_STARTUP_CHECK_HOME;
  if (!home || process.env.HOME !== home || process.env.CFFIXED_USER_HOME !== home ||
      path.dirname(home) !== realpathSync(tmpdir()) || !path.basename(home).startsWith('mu-startup-check-')) {
    throw Error('The startup check requires an isolated temporary home.');
  }
  const profile = path.join(home, 'chromium-profile');
  const dir = path.join(home, 'notes');
  if (workspaceDir(process.argv.slice(1)) !== dir || app.commandLine.getSwitchValue('user-data-dir') !== profile) {
    throw Error('The startup check requires its temporary workspace and Chromium profile.');
  }
  app.setPath('userData', profile);
  app.setPath('sessionData', profile);
  await app.whenReady();
  if (nativeTheme.themeSource !== 'light') throw Error('Expected a light application window.');

  const workspace = startWorkspace(path.join(process.resourcesPath, 'bin', 'mu-workspace'), dir);
  let win;
  try {
    const url = await workspace.ready;
    const launches = [], copies = [];
    const options = {
      openBrowser: async target => { launches.push(target); },
      writeText: async text => { copies.push(text); },
    };
    win = await createEditor(url, options);
    const contents = win.webContents;
    await waitFor(contents, '!!document.querySelector(\'.cm-content[contenteditable="true"] .cm-line:last-child\') && typeof window.muFinishWindow === "function"');
    if (app.commandLine.hasSwitch('mu-capture-toolbar')) {
      const screenshot = await contents.capturePage({ x: 0, y: 0, width: win.getContentBounds().width, height: 160 }, { stayHidden: true });
      writeFileSync(path.join(home, 'toolbar.png'), screenshot.toPNG());
    }
    contents.debugger.attach();
    try {
      await checkEditing(contents);
      await checkToolbar(win);
      await checkLaunch(contents, launches, url + '#library');
      await checkNewNote(contents, launches, url);
      await checkLibrary(contents);
      await checkBackgroundCopy(win, copies, dir);
      await checkImageExport(contents, copies, home);
    } finally {
      contents.debugger.detach();
    }
    await closeEditor(win);
    if (win.isDestroyed()) throw Error('Closing the window stopped the browser workspace.');
    console.log('PASS packaged browser button, shortcut, note handoff and background workspace');
    setMenu(url, options);
    await checkWindows(dir, win, quitEditors);
  } finally {
    await workspace.stop();
    if (win && !win.isDestroyed()) win.destroy();
  }
}

async function checkWindows(dir, original, quitEditors) {
  const file = Menu.getApplicationMenu().items.find(item => item.label === 'File').submenu;
  const dock = app.dock.getMenu();
  assert.equal(dock.items.length, 1);
  const item = dock.items[0];
  assert.match(item.label, /^(新建窗口|New Window)$/);
  assert.ok(!file.items.some(entry => entry.label === item.label || entry.label === 'New Window' ||
    entry.accelerator === 'Cmd+Alt+N'));
  console.log('PASS native Dock menu', item.label, 'and no New Window in File');
  const read = name => readFileSync(path.join(dir, name + '.md'), 'utf8');
  const open = async (win, name) => {
    const c = win.webContents;
    const card = `document.querySelector('.mu-card-open[aria-label="${name}.md"]')`;
    await waitFor(c, card + '?.checkVisibility()');
    await c.executeJavaScript(card + '.click()');
    await waitFor(c, `document.activeElement?.matches('.cm-content') && !document.activeElement.closest('[inert]') &&
      document.activeElement.textContent.includes('${name}')`);
  };
  const create = async (name, trigger) => {
    const count = BrowserWindow.getAllWindows().length;
    const created = new Promise(resolve => app.once('browser-window-created', (_, win) => {
      win.webContents.once('did-finish-load', () => resolve(win));
    }));
    trigger();
    const win = await created;
    assert.ok(!win.isVisible() && !win.isFocused());
    assert.equal(win.webContents.getURL(), original.webContents.getURL() + '#library');
    win.webContents.debugger.attach();
    await open(win, name);
    assert.equal(BrowserWindow.getAllWindows().length, count + 1);
    return win;
  };
  const type = (win, text) => win.webContents.debugger.sendCommand('Input.insertText', {text});
  const save = win => win.webContents.executeJavaScript('window.muFinishWindow()');
  const closed = win => new Promise(resolve => win.once('closed', resolve));
  const first = await create('Alpha', () => item.click(item, undefined, {}));
  const second = await create('Beta', () => {
    // Send to Electron itself. DevTools key events bypass before-input-event.
    for (const type of ['keyDown', 'keyUp']) {
      first.webContents.sendInputEvent({ type, keyCode: 'N', modifiers: ['meta', 'alt'] });
    }
  });
  assert.ok(await first.webContents.executeJavaScript("document.querySelector('.cm-content').textContent.includes('Alpha')"));
  console.log('PASS Dock callback and local Cmd+Option+N each opened one library window');
  const view = Menu.getApplicationMenu().items.find(item => item.label === 'View').submenu;
  const zoom = view.items.find(item => item.label === 'Zoom In');
  const scale = "document.getElementById('mu').style.getPropertyValue('--mu-zoom')";
  zoom.click(zoom, first, {});
  await waitFor(first.webContents, scale + " === '1.1'");
  assert.equal(await second.webContents.executeJavaScript(scale), '1');
  await type(first, 'one ');
  await type(second, 'two ');
  assert.equal(await save(first), '');
  assert.equal(await save(second), '');
  assert.equal(read('Alpha'), '# one Alpha');
  assert.equal(read('Beta'), '# two Beta');
  assert.ok(await original.webContents.executeJavaScript("document.querySelector('.cm-content').textContent.includes('图片导出')"));
  await second.webContents.executeJavaScript("document.querySelector('.mu-to-library').click()");
  await open(second, 'Alpha');
  await type(first, 'live ');
  assert.equal(await save(first), '');
  await waitFor(second.webContents, "document.querySelector('.cm-content').textContent.includes('one live Alpha')");
  await type(second, 'pending ');
  await type(first, 'saved ');
  assert.equal(await save(first), '');
  assert.ok(await save(second));
  assert.equal(read('Alpha'), '# one live saved Alpha');
  await waitFor(second.webContents, "document.querySelector('.mu-save-conflict').checkVisibility()");
  assert.ok(await second.webContents.executeJavaScript("document.querySelector('.cm-content').textContent.includes('pending')"));
  const edit = Menu.getApplicationMenu().items.find(item => item.label === 'Edit').submenu;
  const undo = edit.items.find(item => item.label === 'Undo');
  undo.click(undo, second, {});
  await waitFor(second.webContents, "!document.querySelector('.mu-save-conflict').checkVisibility()");
  await type(first, 'close ');
  const done = closed(first);
  first.close();
  await done;
  assert.equal(read('Alpha'), '# one live saved close Alpha');
  await waitFor(second.webContents, "document.querySelector('.cm-content').textContent.includes('close Alpha')");
  await type(second, 'quit ');
  const all = Promise.all([closed(second), closed(original)]);
  quitEditors();
  await all;
  assert.ok(read('Alpha').includes('quit '));
  console.log('PASS packaged New Window, targeted zoom and undo, shared library, independent edits, live updates, conflict, close and quit saves');
}

async function waitFor(contents, condition) {
  const deadline = Date.now() + 18000;
  for (;;) {
    const result = await contents.executeJavaScript(condition);
    if (result) return result;
    if (Date.now() >= deadline) throw Error('Timed out waiting for ' + condition);
    await delay(80);
  }
}

async function click(contents, x, y, modifiers = 0) {
  for (const type of ['mousePressed', 'mouseReleased']) {
    await contents.debugger.sendCommand('Input.dispatchMouseEvent', { type, x, y, modifiers, button: 'left', clickCount: 1 });
  }
}

async function key(contents, name, keyCode, modifiers = 0, text = '') {
  const code = /^[a-z]$/.test(name) ? 'Key' + name.toUpperCase() : name;
  const params = { key: name, code, modifiers, windowsVirtualKeyCode: keyCode };
  await contents.debugger.sendCommand('Input.dispatchKeyEvent', { ...params, type: 'keyDown', text });
  await contents.debugger.sendCommand('Input.dispatchKeyEvent', { ...params, type: 'keyUp' });
}

async function checkEditing(contents) {
  await waitFor(contents, 'document.querySelector(".cm-line:last-child")?.textContent === "Ready."');
  const point = await contents.executeJavaScript(`(() => {
    const line = document.querySelector('.cm-line:last-child');
    const range = document.createRange();
    range.selectNodeContents(line);
    const rect = range.getBoundingClientRect();
    return { x: rect.right + 1, y: rect.top + rect.height / 2 };
  })()`);
  await click(contents, point.x, point.y);
  const send = (method, params) => contents.debugger.sendCommand('Input.' + method, params);
  await send('insertText', { text: ' Keyboard' });
  await key(contents, 'Enter', 13, 0, '\r');
  for (const text of ['zhong', '中文']) {
    await send('imeSetComposition', { text, selectionStart: text.length, selectionEnd: text.length });
  }
  await send('insertText', { text: '中文' });
  await waitFor(contents, 'document.querySelector(".cm-line:last-child")?.textContent === "中文"');
  await key(contents, 'ArrowLeft', 37, 8);
  await key(contents, 'ArrowLeft', 37, 8);
  await waitFor(contents, 'window.getSelection()?.toString() === "中文"');
  await send('insertText', { text: '已存。' });
  const wrap = '在同一段写中英文 editor feedback。' + '快速唤醒，以及跨节点调度的复杂度。'.repeat(16);
  await send('insertText', { text: wrap });
  const caret = () => contents.executeJavaScript(`(() => {
    const line = document.querySelector('.cm-line:last-child');
    const selection = window.getSelection();
    const range = document.createRange();
    range.setStart(selection.focusNode, selection.focusOffset);
    range.collapse(true);
    const y = range.getBoundingClientRect().top - line.getBoundingClientRect().top;
    range.setStart(line, 0);
    return { y, offset: range.toString().length };
  })()`);
  const end = await caret();
  await key(contents, 'ArrowUp', 38, 8);
  const above = await caret();
  if (end.y - above.y < 5 || above.offset < 3 || above.offset >= end.offset ||
      !await contents.executeJavaScript('window.getSelection().toString().length > 0')) {
    throw Error('Shift-Up did not extend the selection onto the preceding visual line.');
  }
  await key(contents, 'ArrowDown', 40, 8);
  const restored = await caret();
  if (Math.abs(restored.y - end.y) > 1 || restored.offset !== end.offset ||
      !await contents.executeJavaScript('window.getSelection().isCollapsed')) {
    throw Error('Shift-Down did not return to the original position on the wrapped line.');
  }
  await checkWrapBoundary(contents);
  await contents.executeJavaScript('window.muAdjustZoom(2)');
  await checkWrapBoundary(contents);
  await contents.executeJavaScript('window.muAdjustZoom(0)');
  await key(contents, 'ArrowDown', 40, 4);
  const start = await contents.executeJavaScript(`(() => {
    const text = document.createTreeWalker(document.querySelector('.cm-line:last-child'), NodeFilter.SHOW_TEXT).nextNode();
    const r = document.createRange();
    r.setStart(text, 3);
    r.collapse(true);
    const rect = r.getBoundingClientRect();
    return { x: rect.left, y: rect.top + rect.height / 2 };
  })()`);
  await click(contents, start.x, start.y, 8);
  if (await contents.executeJavaScript('window.getSelection().toString()') !== wrap) {
    throw Error('Shift-click did not select the wrapped text exactly.');
  }
  await checkProseSelection(contents);
  await contents.executeJavaScript('window.muAdjustZoom(2)');
  await checkProseSelection(contents);
  await contents.executeJavaScript('window.muAdjustZoom(0)');
  console.log('PASS justified paragraphs and per-row selection at default and 125% zoom');
  await key(contents, 'Backspace', 8);
  const error = await contents.executeJavaScript('window.muFinishWindow()');
  if (error) throw Error(String(error));
}

async function checkProseSelection(contents) {
  // Use the browser's actual selected text, not the editor's content box.
  await waitFor(contents, `(() => {
    const line = document.querySelector('.cm-line:last-child');
    const box = line.getBoundingClientRect();
    const rows = [...window.getSelection().getRangeAt(0).getClientRects()].filter(r => r.width);
    const marks = [...document.querySelectorAll('.mu-selected-text')].map(m => m.getBoundingClientRect());
    const near = (a, b) => Math.abs(a - b) < 1;
    if (rows.length < 3 || marks.length !== rows.length || rows[0].left <= box.left ||
        rows.at(-1).right >= box.right - 1 || !near(marks[0].top, box.top) ||
        !near(marks.at(-1).bottom, box.bottom)) return false;
    return rows.every((r, i) =>
      (i === rows.length - 1 || near(r.right, box.right)) &&
      near(marks[i].left, r.left) && near(marks[i].right, r.right) &&
      near(marks[i].height, marks[0].height) && (!i || near(marks[i - 1].bottom, marks[i].top)));
  })()`);
}

async function checkWrapBoundary(contents) {
  // A collapsed DOM Range can report either side of a soft wrap. Measure the
  // glyphs on both sides, then compare the actual painted cursor with them.
  const boundary = await contents.executeJavaScript(`(() => {
    const line = document.querySelector('.cm-line:last-child');
    const text = line.firstChild;
    const range = document.createRange();
    let previous;
    for (let i = 0; i < text.length; i++) {
      range.setStart(text, i);
      range.setEnd(text, i + 1);
      const rect = range.getBoundingClientRect();
      if (previous && rect.top > previous.bottom && /[一-龥]{2}/.test(text.data.slice(i - 1, i + 1))) {
        return { offset: i, raw: text.data,
          before: { x: previous.left + previous.width / 4, y: (previous.top + previous.bottom) / 2, edge: previous.right },
          after: { x: rect.right - rect.width / 4, y: (rect.top + rect.bottom) / 2, edge: rect.left } };
      }
      previous = rect;
    }
    throw Error('Expected adjacent Chinese characters on separate visual lines.');
  })()`);
  const expected = boundary.raw.slice(0, boundary.offset) + '验' + boundary.raw.slice(boundary.offset);
  for (const [from, arrow, keyCode] of [[boundary.before, 'ArrowRight', 39], [boundary.after, 'ArrowLeft', 37]]) {
    await click(contents, from.x, from.y);
    await key(contents, arrow, keyCode);
    const caret = await contents.executeJavaScript(`new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => {
      const selection = window.getSelection();
      const rect = document.querySelector('.cm-cursor-primary').getBoundingClientRect();
      resolve({offset: selection.focusOffset, x: rect.left, top: rect.top, bottom: rect.bottom});
    })))`);
    if (caret.offset !== boundary.offset || Math.abs(caret.x - from.edge) > 2 ||
        caret.top >= from.y || caret.bottom <= from.y) {
      throw Error(arrow + ' put the caret on the wrong side of a soft wrap: ' + JSON.stringify(caret));
    }
    await contents.debugger.sendCommand('Input.insertText', {text: '验'});
    const actual = await contents.executeJavaScript("document.querySelector('.cm-line:last-child').textContent");
    if (actual !== expected) throw Error(arrow + ' followed by input edited the wrong position at a soft wrap.');
    await key(contents, 'Backspace', 8);
  }
}

async function checkTitleBar(win, y) {
  const contents = win.webContents;
  const hit = require(path.join(process.resourcesPath, 'bin', 'titlebar.node'));
  const handle = win.getNativeWindowHandle();
  const original = win.getBounds();
  const area = screen.getDisplayMatching(original).workArea;
  const frames = [];
  for (const target of [area, original]) {
    const { x, buttons, width } = await contents.executeJavaScript(`(() => {
      const center = el => { const r = el.getBoundingClientRect(); return r.x + r.width / 2; };
      return { x: center(document.querySelector('.mu-note-nav .mu-spacer')), width: innerWidth,
        buttons: [...document.querySelectorAll('.mu-note-nav button')].filter(b => b.checkVisibility()).map(center) };
    })()`);
    if (!hit(handle, x, y, 3) || hit(handle, x, y, 4) || hit(handle, x, 2) || hit(handle, x, 110) ||
        [2, 23, 46, 69, ...buttons, width - 2].some(left => hit(handle, left, y))) {
      throw Error('Unexpected native title bar hit region.');
    }

    // Exercise the same AppKit action as the event monitor without sending
    // input to the desktop. Recompute button locations after each resize.
    assert.ok(hit(handle, x, y, 0, true));
    await waitFor(contents, `innerWidth === ${target.width} && innerHeight === ${target.height}`);
    const frame = win.getBounds();
    assert.deepEqual(frame, target);
    assert.ok(!win.isFullScreen() && !win.isVisible() && !win.isFocused());
    frames.push({ x, y, buttons, width, frame, fullScreen: win.isFullScreen() });
  }
  console.log('PASS native title bar fill, restore, drag threshold, controls, edges and editor',
    JSON.stringify({ original, area, frames }));
}

async function checkToolbar(win) {
  const contents = win.webContents;
  const outer = win.getBounds();
  const inner = win.getContentBounds();
  if (Math.abs(outer.height - inner.height) > 1 || Math.abs(outer.y - inner.y) > 1) {
    throw Error('The system title bar still occupies a separate row.');
  }
  await waitFor(contents, '!!document.querySelector(\'[aria-label="Back to library"]\')');
  const back = await contents.executeJavaScript(`(() => {
    const rect = document.querySelector('[aria-label="Back to library"]').getBoundingClientRect();
    const paper = document.querySelector('.mu-sheet');
    const bounds = paper.getBoundingClientRect();
    const css = getComputedStyle(document.documentElement);
    return { left: rect.left, x: rect.left + rect.width / 2, y: rect.top + rect.height / 2,
      paperX: bounds.x, paperY: bounds.y, radius: parseFloat(getComputedStyle(paper).borderTopLeftRadius),
      scrollbar: getComputedStyle(document.querySelector('.cm-scroller')).scrollbarWidth,
      inset: parseFloat(css.getPropertyValue('--mygo-titlebar-inset-left')),
      height: parseFloat(css.getPropertyValue('--mygo-titlebar-height')) };
  })()`);
  // Chromium reserves another 16pt after the green button. MyGo starts Back
  // 7pt after that button and centers it vertically on the traffic lights.
  if (!(back.inset >= 60 && Math.abs(back.left - (back.inset - 16 + 7)) <= 1 &&
        back.height > 0 && Math.abs(back.y - back.height / 2) <= 1)) {
    throw Error('The editor toolbar does not align with the window buttons: ' + JSON.stringify(back));
  }
  assert.deepEqual(await contents.executeJavaScript(`[...document.querySelectorAll('.mu-note-nav button')]
    .filter(el => el.checkVisibility()).map(el => el.getAttribute('aria-label'))`),
    ['Back to library', 'Switch notes', 'Open in browser', 'Share via Mu MCP', '事件流']);
  assert.ok(await contents.executeJavaScript(`getComputedStyle(document.querySelector('.mu-note-nav')).borderBottomWidth === '0px' &&
    !document.querySelector('.mu-note-separator').checkVisibility() &&
    !document.querySelector('.mu-note-title > span').checkVisibility()`), 'Mac toolbar omits the divider and duplicate note title');
  assert.ok(await contents.executeJavaScript(`(() => {
    const scroller = document.querySelector('.cm-scroller'), style = getComputedStyle(scroller);
    const inset = getComputedStyle(scroller.querySelector('.cm-content')).paddingTop;
    return style.marginTop === '0px' && parseFloat(inset) > 0 &&
      style.maskImage.startsWith('linear-gradient(') && style.maskImage.includes(inset);
  })()`), 'Top fade ends before the first line of text');
  await checkTitleBar(win, back.y);
  const expectedRadius = Number.parseInt(process.getSystemVersion(), 10) >= 26 ? 12 : 8;
  if (back.paperX !== 4 || back.paperY !== 4 || back.radius !== expectedRadius || back.scrollbar !== 'none') {
    throw Error('Unexpected note sheet bezel or scrollbar: ' + JSON.stringify(back));
  }
  // The native notebook places the sheet at 232pt for the outline, or leaves
  // 256pt on its right for history. Switching panels closes the other one.
  await key(contents, 'o', 79, 12);
  await waitFor(contents, "document.querySelector('.mu-sheet').getBoundingClientRect().left === 232");
  await key(contents, '\\', 220, 4);
  await waitFor(contents, "document.querySelector('.mu-sheet').getBoundingClientRect().width === 636");
  await key(contents, 'Escape', 27);
  await waitFor(contents, "document.querySelector('.mu-sheet').getBoundingClientRect().width === 892");
  await click(contents, back.x, back.y);
  await waitFor(contents, 'document.querySelector(\'input[type="search"]\')?.checkVisibility()');
}

async function checkLaunch(contents, launches, expected, shortcut = false) {
  if (expected.endsWith('#library')) {
    assert.deepEqual(await contents.executeJavaScript(`[...document.querySelectorAll('.mu-library-tools button')]
      .filter(el => el.checkVisibility()).map(el => el.getAttribute('aria-label'))`), ['New folder', 'Settings']);
    await contents.executeJavaScript(`document.querySelector('[aria-label="Settings"]').click()`);
  }
  if (shortcut) await key(contents, 'b', 66, 4 | 8);
  else await contents.executeJavaScript(`[...document.querySelectorAll('[aria-label="Open in browser"]')]
    .find(button => button.checkVisibility()).click()`);
  const deadline = Date.now() + 3000;
  while (!launches.length && Date.now() < deadline) await delay(30);
  if (launches.length !== 1 || launches.shift() !== expected) throw Error('Unexpected browser destination.');
}

// Exercise the actual destination without launching the user's default browser.
async function checkBrowser(target) {
  const tab = new BrowserWindow({
    show: false, focusable: false, width: 900, height: 700,
    webPreferences: { sandbox: true, contextIsolation: true, backgroundThrottling: false },
  });
  try {
    await tab.loadURL(target);
    await waitFor(tab.webContents, `document.querySelector('.cm-content')?.innerText.includes('正文。')`);
    const flat = await tab.webContents.executeJavaScript(`(() => {
      const sheet = document.querySelector('.mu-sheet');
      const {width, height} = sheet.getBoundingClientRect();
      const style = getComputedStyle(sheet);
      return width === innerWidth && height === innerHeight && style.boxShadow === 'none' &&
        style.borderTopWidth === '0px' && style.borderRadius === '0px' &&
        !document.querySelector('[aria-label="Open in browser"]');
    })()`);
    if (!flat) throw Error('Expected an edge-to-edge browser editor.');
  } finally {
    tab.destroy();
  }
}

async function checkNewNote(contents, launches, url) {
  await key(contents, 'n', 78, 4);
  await waitFor(contents, 'document.activeElement?.matches(".cm-content") && document.activeElement.checkVisibility()');
  await contents.debugger.sendCommand('Input.insertText', { text: '根目录新笔记' });
  await key(contents, 'Enter', 13, 0, '\r');
  await contents.debugger.sendCommand('Input.insertText', { text: '正文。' });
  const target = url + '#note=' + encodeURIComponent('根目录新笔记.md');
  await checkLaunch(contents, launches, target);
  await checkBrowser(target);
  await checkLaunch(contents, launches, target, true);
  await key(contents, 's', 83, 4);
  // Finish the actual pending navigation/save (including the untitled rename)
  // before the outer test shuts the isolated workspace down.
  const error = await contents.executeJavaScript('window.muFinishWindow()');
  if (error) throw Error(String(error));
}

async function checkLibrary(contents) {
  async function press(selector) {
    const target = 'document.querySelector(' + JSON.stringify(selector) + ')';
    // A new note is visible while its initial save still makes the editor inert.
    const hitTarget = `(() => {
      const el = ${target};
      if (!el?.checkVisibility() || el.closest('[inert]')) return null;
      el.scrollIntoView({block:'nearest'});
      const rect = el.getBoundingClientRect();
      const x = rect.left + rect.width / 2, y = rect.top + rect.height / 2;
      return el.contains(document.elementFromPoint(x, y)) ? {x, y} : null;
    })()`;
    const point = await waitFor(contents, hitTarget);
    await click(contents, point.x, point.y);
  }
  await press('[aria-label="Back to library"]');
  // The previous grid stays mounted while the workspace is switching views.
  await waitFor(contents, `(() => {
    const preview = document.querySelector('.mu-card-open[aria-label="根目录新笔记.md"] .mu-preview');
    return preview?.checkVisibility() && !preview.closest('[inert]') && preview.textContent.includes("正文。") &&
      document.querySelector(".mu-card-grid")?.firstElementChild?.matches(".mu-new-note");
  })()`);
  await key(contents, 'k', 75, 4);
  await press('.mu-palette-results [aria-label="根目录新笔记"]');
  await waitFor(contents, 'document.querySelector(".cm-content")?.checkVisibility() && document.querySelector(".cm-content").innerText.includes("正文。")');
  console.log('PASS packaged library, command palette and Markdown card preview');
}

// The hidden window never has OS focus. Simulate a delayed cloud confirmation
// and intercept only the final native call to avoid changing the user's clipboard.
async function checkBackgroundCopy(win, copies, dir) {
  const contents = win.webContents;
  if (typeof clipboard.writeText !== 'function') throw Error('Missing native clipboard API.');
  const name = '根目录新笔记.md';
  const revision = createHash('sha256').update('# 根目录新笔记\n正文。').digest('hex');
  await contents.executeJavaScript(`(() => {
    const send = window.fetch;
    window.fetch = async (url, init) => {
      if (url === 'rpc' && JSON.parse(init.body).Op === 'cloud.share') {
        window.fetch = send;
        await new Promise(resolve => { window.releaseShare = resolve; });
        return Response.json({Data:{endpoint:"https://notes.example.test",revision:${JSON.stringify(revision)}}});
      }
      return send(url, init);
    };
    document.querySelector('.mu-share').click();
  })()`);
  await waitFor(contents, 'typeof window.releaseShare === "function"');
  win.blurWebView();
  await waitFor(contents, '!document.hasFocus()');
  await contents.executeJavaScript('window.releaseShare()');
  await waitFor(contents, `!document.querySelector('.mu-share').disabled`);
  const status = await contents.executeJavaScript(`document.querySelector('.mu-share').textContent`);
  if (status !== 'Copied' || copies.length !== 1 || copies[0] !== 'https://notes.example.test/app/#note=' + name) {
    throw Error('Background share did not copy just the note link.');
  }
  await key(contents, 'k', 75, 4);
  await waitFor(contents, `!!document.querySelector('.mu-palette-results [aria-label="Copy file path"]')`);
  win.blurWebView();
  await waitFor(contents, '!document.hasFocus()');
  await contents.executeJavaScript(`document.querySelector('.mu-palette-results [aria-label="Copy file path"]').click()`);
  const deadline = Date.now() + 3000;
  while (copies.length < 2 && Date.now() < deadline) await delay(30);
  if (copies[1] !== path.join(dir, name)) throw Error('Background path copy failed.');
  console.log('PASS unfocused Share and Copy file path via the native clipboard bridge');
}

// Exercise the packaged Go host's CSP, the real preload bridge and Chromium's
// download route. Only the final clipboard write and save dialog are replaced.
async function checkImageExport(contents, copies, home) {
  await contents.executeJavaScript('window.muMenuAction("new")');
  await waitFor(contents, 'document.activeElement?.matches(".cm-content") && !document.activeElement.innerText.includes("正文") && !document.activeElement.closest("[inert]")');
  const block = '\n\n```mu-html height=110\n<article class="card">邮件投递记录 · 收件人和状态，投递失败后按策略进行重试。</article>\n```';
  await contents.debugger.sendCommand('Input.insertText', {text:'图片导出' + block.repeat(4) + '\n\n正文。'});
  async function press(label) {
    const selector = JSON.stringify('[aria-label="' + label + '"]');
    await waitFor(contents, `[...document.querySelectorAll(${selector})].some(el => el.checkVisibility() && !el.disabled)`);
    await contents.executeJavaScript(`[...document.querySelectorAll(${selector})].find(el => el.checkVisibility()).click()`);
  }
  await waitFor(contents, 'document.querySelectorAll(".mu-html-preview iframe").length === 4');
  await press('Switch notes');
  await press('Markdown with images…');
  await press('Copy Markdown');
  await waitFor(contents, 'document.querySelector("dialog [role=status]")?.textContent === "Markdown copied."');
  const text = copies.at(-1);
  if (text.length <= 65536 || text.split('data:image/png;base64,iVBOR').length !== 5 || !text.trimEnd().endsWith('正文。')) {
    throw Error('Unexpected inline copy length ' + text.length + ', PNG count ' + (text.split('data:image/png;').length - 1));
  }
  const saved = new Promise(resolve => contents.session.once('will-download', (_event, item) => {
    item.setSavePath(path.join(home, 'export.zip'));
    item.once('done', (_event, state) => resolve(state));
  }));
  await press('Download ZIP');
  if (await saved !== 'completed') throw Error('Packaged ZIP download failed.');
  await press('Close');
  console.log('PASS packaged Markdown with inline PNGs and local ZIP download');
  await click(contents, ...await contents.executeJavaScript(`(() => {
    const button = document.querySelectorAll('.mu-html-comment')[1];
    button.scrollIntoView({block:'center'});
    const rect = button.getBoundingClientRect();
    return [rect.left + rect.width / 2, rect.top + rect.height / 2];
  })()`));
  await waitFor(contents, 'document.activeElement?.matches(".mu-comment-box textarea")');
  await contents.debugger.sendCommand('Input.insertText', {text:'请检查投递记录'});
  await key(contents, 'Enter', 13, 2);
  await waitFor(contents, '!!document.querySelector(".mu-block-highlight")');
  await contents.executeJavaScript('document.querySelectorAll(".mu-html-comment")[1].click()');
  await waitFor(contents, 'document.querySelector(".mu-comment-box textarea")?.value === "请检查投递记录"');
  await key(contents, 'Escape', 27);
  console.log('PASS packaged whole HTML block comment and reopen');
}

module.exports = { checkStartup };
