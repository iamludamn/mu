'use strict';
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const { chromium } = require('playwright-core');

async function run() {
  const [stage, executablePath] = process.argv.slice(2);
  const html = `<!doctype html><script src="wasm_exec.js"></script><script>
    const runtime = new Go();
    WebAssembly.instantiateStreaming(fetch('probe.wasm'), runtime.importObject)
      .then(result => runtime.run(result.instance));
  </script>`;
  const server = http.createServer((req, res) => {
    const file = req.url.slice(1);
    if (!file) {
      res.writeHead(200, {'Content-Type': 'text/html'}).end(html);
      return;
    }
    if (!/^(probe\.wasm|wasm_exec\.js|fonts\/[A-Za-z0-9-]+\.otf)$/.test(file)) {
      res.writeHead(404).end();
      return;
    }
    const mime = file.endsWith('.wasm') ? 'application/wasm' : file.endsWith('.js') ? 'text/javascript' : 'font/otf';
    res.setHeader('Content-Type', mime);
    fs.createReadStream(path.join(stage, file)).on('error', () => res.writeHead(404).end()).pipe(res);
  });
  let browser, timer;
  try {
    await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
    browser = await chromium.launch({headless: true, executablePath});
    const page = await browser.newPage({viewport: {width: 920, height: 740}, reducedMotion: 'reduce'});
    console.log('Chromium', browser.version(), process.platform);
    await new Promise((resolve, reject) => {
      timer = setTimeout(() => reject(new Error('frame benchmark timed out')), 180000);
      page.on('pageerror', reject);
      page.on('console', message => {
        const line = message.text();
        if (message.type() === 'log') console.log(line);
        if (/^(panic:|fatal error:)/.test(line)) reject(new Error(line));
        if (line === 'FRAME_PROBE_FINISHED') resolve();
      });
      page.goto('http://127.0.0.1:' + server.address().port).catch(reject);
    });
  } finally {
    clearTimeout(timer);
    if (browser) await browser.close();
    server.closeAllConnections();
    server.close();
  }
}
run().catch(error => { console.error(error); process.exitCode = 1; });
