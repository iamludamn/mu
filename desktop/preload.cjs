'use strict';

const { contextBridge, ipcRenderer } = require('electron');

// Expose a workspace action, never a general URL opener.
contextBridge.exposeInMainWorld('muDesktop', {
  openBrowser: (kind, path) => ipcRenderer.invoke('mu:open-browser', kind, path),
});
