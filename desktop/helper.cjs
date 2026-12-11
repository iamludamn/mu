'use strict';

const { spawn } = require('node:child_process');
const path = require('node:path');
const { createInterface } = require('node:readline');

function workspaceDir(argv) {
  for (let i = 0; i < argv.length; i++) {
    const match = /^--?dir(?:=(.*))?$/.exec(argv[i]);
    if (!match) continue;
    const dir = match[1] ?? argv[i + 1];
    if (!dir) throw new Error('Please supply a notes folder after --dir.');
    return path.resolve(dir);
  }
}

function capabilityURL(line) {
  // Accept only the exact form printed by Go (127.0.0.1, ephemeral port,
  // crypto/rand.Text base32 capability). Never echo the line in an error.
  if (!/^http:\/\/127\.0\.0\.1:[1-9]\d{0,4}\/[A-Z2-7]{26,}\/$/.test(line)) {
    throw new Error('The workspace service returned an invalid address.');
  }
  return new URL(line).href;
}

function safeDiagnostic(text) {
  return text.replace(/https?:\/\/[^\s"'<>]+/gi, '[address]');
}

// Keep stdin open for the lifetime of the desktop process. If Electron is
// killed, the OS closes the pipe and the workspace still gets to release files.
function startWorkspace(executable, dir) {
  const args = ['-desktop-host'];
  if (dir) args.push('-dir', dir);
  const child = spawn(executable, args, { stdio: ['pipe', 'pipe', 'pipe'], windowsHide: true });
  child.stdin.on('error', () => {}); // A workspace that has already exited may close the pipe first.
  let diagnostic = '';
  child.stderr.setEncoding('utf8');
  child.stderr.on('data', chunk => { diagnostic = (diagnostic + chunk).slice(-4096); });
  const exited = new Promise(resolve => child.once('close', (code, signal) => resolve({ code, signal })));

  const ready = new Promise((resolve, reject) => {
    const lines = createInterface({ input: child.stdout });
    const timer = setTimeout(() => reject(new Error('The workspace service did not finish opening the notebook.')), 60000);
    const finish = () => { clearTimeout(timer); lines.close(); };
    lines.once('line', line => {
      finish();
      try { resolve(capabilityURL(line)); }
      catch (error) { reject(error); }
    });
    child.once('error', error => {
      finish();
      reject(new Error('Could not launch the Mu workspace service: ' + error.message));
    });
    exited.then(() => {
      finish();
      const detail = safeDiagnostic(diagnostic.trim());
      reject(new Error(detail || 'The workspace service exited before opening the notebook.'));
    });
  });

  let stopping;
  function stop() {
    if (!stopping) {
      child.stdin.end();
      // Allow the Go server to drain active requests and close its databases
      // before recovering from a hung process.
      const deadline = setTimeout(() => child.kill('SIGKILL'), 8000);
      stopping = exited.finally(() => clearTimeout(deadline));
    }
    return stopping;
  }
  return { ready, exited, stop };
}

module.exports = { capabilityURL, safeDiagnostic, startWorkspace, workspaceDir };
