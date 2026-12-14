'use strict';

const { contextBridge, ipcRenderer } = require('electron');

// Expose only the specific actions needed by the editor.
contextBridge.exposeInMainWorld('muDesktop', {
  copyText: text => ipcRenderer.invoke('mu:copy-text', text),
  openBrowser: (kind, path) => ipcRenderer.invoke('mu:open-browser', kind, path),
});

// AppKit owns dragging in a normal window. In full screen Chromium delivers
// clicks to the page instead. Only accept a stationary second press on chrome.
if (process.platform === 'darwin') {
  let press;
  const blank = event => event.isTrusted && event.button === 0 && !event.ctrlKey &&
    event.clientY >= 5 && event.clientX >= 5 && event.clientX < innerWidth - 5 &&
    event.target.matches('.mu-note-nav, .mu-note-nav > .mu-spacer, .mu-library-top, .mu-outline-top, .mu-library-header');
  window.addEventListener('mousedown', event => {
    press = event.detail === 2 && blank(event) ? event : null;
  });
  window.addEventListener('mousemove', event => {
    if (press && Math.hypot(event.screenX - press.screenX, event.screenY - press.screenY) > 3) press = null;
  });
  window.addEventListener('dblclick', event => {
    if (press && blank(event) && press.target === event.target &&
        Math.hypot(event.screenX - press.screenX, event.screenY - press.screenY) <= 3) {
      ipcRenderer.send('mu:exit-full-screen');
    }
    press = null;
  });
}
