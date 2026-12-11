'use strict';

const { app, BrowserWindow } = require('electron');
const { realpathSync } = require('node:fs');
const { tmpdir } = require('node:os');
const { setTimeout: delay } = require('node:timers/promises');
const path = require('node:path');
const { startWorkspace, workspaceDir } = require('./helper.cjs');

// A hidden window still gets Chromium compositor frames for the WASM editor.
// The activation policy keeps the process out of the Dock and prevents focus.
async function checkStartup(configureSession) {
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

  const workspace = startWorkspace(path.join(process.resourcesPath, 'bin', 'mu-workspace'), dir);
  let win;
  try {
    const url = await workspace.ready;
    win = new BrowserWindow({
      show: false, focusable: false, paintWhenInitiallyHidden: true,
      width: 900, height: 700,
      webPreferences: { sandbox: true, nodeIntegration: false, contextIsolation: true, backgroundThrottling: false },
    });
    const contents = win.webContents;
    configureSession(contents, url);
    await win.loadURL(url);
    const deadline = Date.now() + 18000;
    while (!await contents.executeJavaScript(
      'typeof window.muFinishEditing === "function" && !!document.querySelector("textarea[inputmode=text]")'
    )) {
      if (Date.now() >= deadline) throw Error('The packaged Mu editor did not initialize.');
      await delay(80);
    }
    const error = await contents.executeJavaScript(`(() => {
      const input = document.querySelector("textarea[inputmode=text]");
      input.focus();
      input.dispatchEvent(new InputEvent("beforeinput", {
        bubbles: true, cancelable: true, inputType: "insertText", data: "StartupProbe"
      }));
      return window.muFinishWindow();
    })()`);
    if (error) throw Error(String(error));
  } finally {
    await workspace.stop();
    if (win && !win.isDestroyed()) win.destroy();
  }
}

module.exports = { checkStartup };
