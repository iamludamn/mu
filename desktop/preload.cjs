'use strict';

const { contextBridge, ipcRenderer } = require('electron');

// Expose only the specific actions needed by the editor.
contextBridge.exposeInMainWorld('muDesktop', {
  copyText: text => ipcRenderer.invoke('mu:copy-text', text),
  openBrowser: (kind, path) => ipcRenderer.invoke('mu:open-browser', kind, path),
});
