'use strict';

const { app, BrowserWindow, clipboard, dialog, Menu, nativeTheme, screen, shell } = require('electron');
const { createHash } = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const { safeDiagnostic, startWorkspace, workspaceDir } = require('./helper.cjs');

app.once('ready', () => { nativeTheme.themeSource = 'light'; });

const mac = process.platform === 'darwin';
const startupCheck = mac && app.commandLine.hasSwitch('mu-check-startup');
const macWindowOptions = {
  titleBarStyle: 'hidden', titleBarOverlay: true,
  trafficLightPosition: { x: 16, y: 18 },
};
// Most recently focused last. Each editor has its own renderer and close
// handshake, but all use one workspace capability and Electron session.
const editors = new Set();
const checkingClose = new Set();
function currentEditor() { return [...editors].at(-1); }
let workspace;
let quitting = false;
let stopping = false;
let stopped = false;
let hostLost = false;
let browserOpened = false;
let exitCode = 0;

function windowBounds(area) {
  const height = Math.max(1, Math.floor(Math.min(1089, area.height * 0.9, area.width * 0.9 * 99 / 70)));
  const width = Math.max(1, Math.round(height * 70 / 99));
  return { width, height, minWidth: Math.min(440, width), minHeight: Math.min(360, height) };
}

function configureSession(contents, url, {
  openBrowser = target => shell.openExternal(target),
  writeText = text => clipboard.writeText(text),
} = {}) {
  // Tahoe rounds standard AppKit windows to 16pt. Let the inset paper share
  // that center; full-screen windows use the notebook radius.
  if (mac && Number.parseInt(process.getSystemVersion(), 10) >= 26) {
    contents.on('dom-ready', () => contents.insertCSS(':root { --mu-window-radius: 16px }').catch(() => {}));
  }
  const origin = new URL(url).origin;
  const isPage = raw => typeof raw === 'string' && raw.split('#', 1)[0] === url;
  const fromEditor = event => event.senderFrame === contents.mainFrame && isPage(contents.getURL());
  const win = BrowserWindow.fromWebContents(contents);
  if (mac) {
    const base = app.isPackaged ? process.resourcesPath : path.resolve(__dirname, '..');
    require(path.join(base, 'bin', 'titlebar.node'))(win.getNativeWindowHandle());
  }
  // Saving and verifying a share can outlast focus. Keep this a write-only
  // operation scoped to the trusted editor, with no clipboard reads via IPC.
  contents.ipc.handle('mu:copy-text', async (event, text) => {
    if (!fromEditor(event) || typeof text !== 'string' || !text || text.length > 16 * 1024 * 1024) {
      throw Error('Invalid clipboard request.');
    }
    await writeText(text);
  });
  contents.ipc.handle('mu:open-browser', async (event, kind, path) => {
    if (!fromEditor(event) || !['note', 'folder'].includes(kind) || typeof path !== 'string') {
      throw Error('Invalid notebook location.');
    }
    // The host's per-launch capability must stay on this exact loopback URL.
    const fragment = path ? kind + '=' + encodeURIComponent(path) : 'library';
    try {
      await openBrowser(url + '#' + fragment);
      browserOpened = true;
    } catch {
      throw Error('Could not open Mu in the default browser.');
    }
  });
  const allowClipboard = (sender, permission) => !!sender && editors.has(BrowserWindow.fromWebContents(sender)) &&
    isPage(sender.getURL()) &&
    ['clipboard-read', 'clipboard-sanitized-write', 'clipboard-write'].includes(permission);
  contents.session.setPermissionCheckHandler((sender, permission, requestingOrigin) =>
    allowClipboard(sender, permission) && URL.parse(requestingOrigin)?.origin === origin);
  contents.session.setPermissionRequestHandler((sender, permission, reply, details) =>
    reply(allowClipboard(sender, permission) && details.isMainFrame && isPage(details.requestingUrl)));
  contents.on('will-frame-navigate', event => {
    if (!event.isMainFrame || !isPage(event.url)) event.preventDefault();
  });
  contents.on('will-redirect', event => {
    if (!event.isMainFrame || !isPage(event.url)) event.preventDefault();
  });
  contents.setWindowOpenHandler(({ url: target }) => {
    const external = URL.parse(target);
    if (isPage(contents.getURL()) && external && external.origin !== origin &&
        ['https:', 'http:', 'mailto:'].includes(external.protocol)) {
      shell.openExternal(external.href).catch(() => {
        if (!win.isDestroyed()) void dialog.showMessageBox(win, { message: 'Could not open the link in its default application.' });
      });
    }
    return { action: 'deny' };
  });
}

function editorItem(label, accelerator, action) {
  return { label, accelerator, click: (_, win) => runInEditor(win, 'window.muMenuAction?.(' + JSON.stringify(action) + ')') };
}

function runInEditor(win, script) {
  if (editors.has(win) && !win.isDestroyed()) {
    win.webContents.executeJavaScript(script).catch(() => {});
  }
}

function newWindow(url, options) {
  if (quitting || stopping || hostLost) return;
  createEditor(url, { ...options, library: true }).catch(error => {
    if (startupCheck) return failCheck(error);
    if (!stopping) dialog.showErrorBox('Mu could not open a window', safeDiagnostic(error.message));
  });
}

function setMenu(url, options = {}) {
  if (mac) {
    const label = app.getPreferredSystemLanguages()[0]?.startsWith('zh') ? '新建窗口' : 'New Window';
    app.dock.setMenu(Menu.buildFromTemplate([{ label, click: () => newWindow(url, options) }]));
  }
  const zoom = (label, accelerator, step) => ({
    label, accelerator, click: (_, win) => runInEditor(win, 'window.muAdjustZoom?.(' + step + ')'),
  });
  const file = [editorItem('New Note', 'CmdOrCtrl+N', 'new'), editorItem('Save', 'CmdOrCtrl+S', 'save'),
    editorItem('Open in Browser', 'CmdOrCtrl+Shift+B', 'browser'),
    { type: 'separator' }, { role: 'close', accelerator: 'CmdOrCtrl+W' }];
  if (!mac) file.push({ role: 'quit', accelerator: 'Ctrl+Q' });
  const menu = [
    { label: 'File', submenu: file },
    { label: 'Edit', submenu: [
      editorItem('Undo', 'CmdOrCtrl+Z', 'undo'), editorItem('Redo', 'CmdOrCtrl+Shift+Z', 'redo'),
      { type: 'separator' }, { role: 'cut' }, { role: 'copy' }, { role: 'paste' },
      editorItem('Select All', 'CmdOrCtrl+A', 'selectAll'),
    ] },
    { label: 'View', submenu: [
      zoom('Zoom In', 'CmdOrCtrl+=', 1), zoom('Zoom Out', 'CmdOrCtrl+-', -1),
      zoom('Actual Size', 'CmdOrCtrl+0', 0), { type: 'separator' }, { role: 'togglefullscreen' },
    ] },
    { role: 'windowMenu' },
  ];
  if (mac) menu.unshift({ role: 'appMenu' });
  Menu.setApplicationMenu(Menu.buildFromTemplate(menu));
}

async function finishApp() {
  if (stopping) return;
  stopping = true;
  if (workspace) await workspace.stop();
  stopped = true;
  app.exit(exitCode);
}

async function closeEditor(win) {
  if (checkingClose.has(win)) return;
  checkingClose.add(win);
  let timer;
  try {
    if (hostLost) throw new Error('The workspace service has stopped.');
    const result = await Promise.race([
      win.webContents.executeJavaScript(`(async () => ({
        error: await window.muFinishWindow?.(), connected: window.muCloudConnected?.()
      }))()`),
      new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('The editor did not respond.')), 10000); }),
    ]);
    if (result.error) throw new Error(String(result.error));
    // Browser tabs and cloud sync both need the worker after the window closes.
    if (mac && editors.size === 1 && (result.connected || browserOpened) && !quitting && !win.isDestroyed()) {
      win.hide();
      return;
    }
  } catch (error) {
    if (!win.isDestroyed()) {
      if (startupCheck) return failCheck(error);
      const { response } = await dialog.showMessageBox(win, {
        type: 'warning', message: 'Mu could not save the note.',
        detail: safeDiagnostic(error.message),
        buttons: ['Keep Editing', 'Close Without Saving'], defaultId: 0, cancelId: 0,
      });
      if (response === 0) { quitting = false; return; }
    }
  } finally {
    clearTimeout(timer);
    checkingClose.delete(win);
  }
  // Saving has been acknowledged (or the user explicitly discarded the draft).
  // Destroy bypasses another native close event and a duplicate unload prompt.
  if (!win.isDestroyed()) win.destroy();
}

async function openWorkspace(dir) {
  const executable = process.platform === 'win32' ? 'mu-workspace.exe' : 'mu-workspace';
  const base = app.isPackaged ? process.resourcesPath : path.resolve(__dirname, '..');
  workspace = startWorkspace(path.join(base, 'bin', executable), dir);
  const url = await workspace.ready;
  if (stopping) return;
  workspace.exited.then(() => {
    if (stopping) return;
    hostLost = true;
    const win = currentEditor();
    if (win) void dialog.showMessageBox(win, {
      type: 'error', message: 'The workspace service stopped unexpectedly.',
      detail: 'Copy any unsaved text before closing and reopening Mu.',
    });
  });
  setMenu(url);
  await createEditor(url);
}

async function createEditor(url, { library = false, ...session } = {}) {
  const base = app.isPackaged ? process.resourcesPath : path.resolve(__dirname, '..');
  const icon = path.join(base, app.isPackaged ? '' : 'assets', 'icon.png');
  const win = new BrowserWindow({
    title: 'Mu', show: false, backgroundColor: '#ffffff', autoHideMenuBar: true,
    ...windowBounds(screen.getPrimaryDisplay().workAreaSize),
    ...(mac ? macWindowOptions : { icon }),
    ...(startupCheck ? { focusable: false, width: 900, height: 700 } : {}),
    webPreferences: {
      backgroundThrottling: !startupCheck, sandbox: true, nodeIntegration: false,
      contextIsolation: true, preload: path.join(__dirname, 'preload.cjs'),
    },
  });
  editors.add(win);
  win.on('focus', () => { editors.delete(win); editors.add(win); });
  win.on('closed', () => {
    editors.delete(win);
    if (quitting) currentEditor()?.close();
  });
  // Mu consumes modified keydowns inside its input surface. Handle window
  // shortcuts before that event reaches the renderer (including hidden menus).
  win.webContents.on('before-input-event', (event, input) => {
    if (input.type !== 'keyDown' || input.shift ||
        !(mac ? input.meta && !input.control : input.control && !input.meta)) return;
    if (input.alt) {
      // Option-N can produce a dead key. Match the physical key in Mu only.
      if (mac && input.code === 'KeyN' && !input.isComposing) {
        event.preventDefault();
        if (!input.isAutoRepeat) newWindow(url, session);
      }
      return;
    }
    switch (input.key.toLowerCase()) {
      case 'w':
        event.preventDefault();
        win.close();
        break;
      case 'q':
        event.preventDefault();
        app.quit();
        break;
    }
  });
  win.on('close', event => { event.preventDefault(); void closeEditor(win); });
  if (!startupCheck) win.once('ready-to-show', () => win.show());
  try {
    configureSession(win.webContents, url, session);
    await win.loadURL(library ? url + '#library' : url);
    return win;
  } catch (error) {
    if (!win.isDestroyed()) win.destroy();
    throw error;
  }
}

function quitEditors() {
  // Close serially so a failed save can cancel the rest of the quit.
  quitting = true;
  currentEditor()?.close();
}

function start() {
  const dir = workspaceDir(process.argv.slice(1));
  // Chromium profiles belong to the Electron shell; Go owns the existing Mu
  // settings and credentials. Independent workspace launches need separate locks.
  const profile = dir ? createHash('sha256').update(dir).digest('hex') : 'default';
  const base = app.commandLine.getSwitchValue('user-data-dir') || path.join(app.getPath('appData'), 'Mu Electron');
  const userData = path.resolve(base, profile);
  fs.mkdirSync(userData, { recursive: true });
  app.setPath('userData', userData);
  app.setPath('sessionData', userData);
  if (!app.requestSingleInstanceLock()) { app.quit(); return; }
  function restoreWindow() {
    const window = currentEditor();
    if (window && !quitting) {
      if (window.isMinimized()) window.restore();
      window.show();
      window.focus();
    }
  }
  app.on('second-instance', restoreWindow);
  if (mac) app.on('activate', restoreWindow);
  app.on('before-quit', event => {
    if (stopped) return;
    event.preventDefault();
    if (editors.size) quitEditors();
    else void finishApp();
  });
  app.on('window-all-closed', () => { void finishApp(); });
  process.on('SIGINT', () => app.quit());
  process.on('SIGTERM', () => app.quit());
  app.whenReady().then(() => openWorkspace(dir)).catch(failStartup);
}

function failStartup(error) {
  if (stopping) return;
  exitCode = 1;
  const detail = safeDiagnostic(error.message);
  const hint = /timeout|locked/i.test(detail) ? '\nClose any other copy of Mu that is using this folder and try again.' : '';
  dialog.showErrorBox('Mu could not open the workspace', detail + hint);
  void finishApp();
}

function failCheck(error) {
  console.error('Mu startup check:', safeDiagnostic(error.message));
  app.exit(1);
}

if (startupCheck) {
  require('./check-startup.cjs').checkStartup({ createEditor, setMenu, closeEditor, quitEditors }).then(
    () => app.exit(0),
    failCheck,
  );
} else {
  try { start(); }
  catch (error) { failStartup(error); }
}
