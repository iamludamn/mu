'use strict';

// python3 scripts/build-web.py --standalone
// NODE_PATH=/path/to/playwright-core/parent node scripts/test-web-sync.cjs /path/to/chromium
const {chromium} = require('playwright-core');
const assert = require('node:assert/strict');
const {spawn, execFile} = require('node:child_process');
const {randomBytes} = require('node:crypto');
const {once} = require('node:events');
const fs = require('node:fs/promises');
const http = require('node:http');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const {setTimeout: sleep} = require('node:timers/promises');
const run = require('node:util').promisify(execFile);

const root = path.resolve(__dirname, '..');
const output = path.join(root, 'dist/web');
const token = randomBytes(32).toString('hex');

async function bind(server) {
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  return server.address().port;
}

async function waitUntil(check, description, timeout = 15000) {
  const deadline = Date.now() + timeout;
  while (!await check()) {
    if (Date.now() >= deadline) throw new Error('Timed out waiting for ' + description);
    await sleep(100);
  }
}

// Two different origins exercise the browser's real CORS preflight on every
// authenticated sync. Only the generated static files can be served here.
const types = {'.html':'text/html', '.js':'application/javascript', '.css':'text/css',
  '.svg':'image/svg+xml', '.otf':'font/otf', '.ttf':'font/ttf', '.woff2':'font/woff2'};
function staticFiles() {
  return http.createServer(async (req, res) => {
    try {
      const relative = decodeURIComponent(new URL(req.url, 'http://localhost').pathname.slice(1)) || 'index.html';
      if (relative.split('/').some(part => !part || part.startsWith('.')) || relative.includes('\\')) throw Error();
      const data = await fs.readFile(path.join(output, relative));
      res.writeHead(200, {'content-type':types[path.extname(relative)] || 'application/octet-stream'}).end(data);
    } catch { res.writeHead(404).end(); }
  });
}

async function checkLibrary(browser, origin) {
  const context = await browser.newContext({viewport:{width:390, height:844}, hasTouch:true, reducedMotion:'reduce'});
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const button = name => page.getByRole('button', {name, exact:true});
  const item = name => page.getByRole('menuitem', {name, exact:true});
  const option = name => page.getByRole('menuitemradio', {name, exact:true});
  const select = async name => {
    await button('Filter by folder').tap();
    await option(name).tap();
  };
  try {
    await page.goto(origin);
    await button('Start writing').waitFor();
    await select('OpenUI');
    await button('Try an example').tap();
    await page.getByRole('tab', {name:'Activity'}).waitFor();
    await button('Dismiss keyboard').tap();
    await button('Dismiss keyboard').waitFor({state:'hidden'});
    await page.setViewportSize({width:320, height:568});
    await page.evaluate(() => window.muAdjustZoom(5));
    assert.ok(await page.locator('.mu-agui-card').evaluate(card =>
      card.scrollWidth <= card.clientWidth + 1 &&
      card.querySelector('.mu-agui-badge').getBoundingClientRect().top >= card.querySelector('h3').getBoundingClientRect().bottom
    ), 'The badge should stack below its heading at maximum zoom');
    await page.evaluate(() => window.muAdjustZoom(0));
    await page.setViewportSize({width:390, height:844});
    await button('Back to library').tap();
    const sample = button('OpenUI example.md');
    await sample.locator('.mu-agui-preview').waitFor();
    assert.ok((await sample.boundingBox()).width > 300, 'A narrow card must use the available space');
    await button('List').tap();
    await sample.getByText(/Shipped 18.*In review 4.*75%/).waitFor();
    assert.ok(!(await sample.innerText()).includes('root ='));
    await button('Settings').tap();
    await item('Appearance').tap();
    await option('System').tap();
    await page.emulateMedia({colorScheme:'dark'});
    await page.locator('.mu-app[data-appearance=dark]').waitFor();
    await page.reload();
    await sample.waitFor();
    assert.equal(await button('List').getAttribute('aria-pressed'), 'true');
    assert.equal(await page.locator('.mu-app').getAttribute('data-appearance'), 'dark');
    await page.emulateMedia({colorScheme:'light'});
    await page.locator('.mu-app[data-appearance=light]').waitFor();
    await button('Cards').tap();
    await button('More creation options').tap();
    await item('New folder').tap();
    await page.getByLabel('Relative path').fill('设计');
    await button('Create').tap();
    await page.getByText('This folder is empty').waitFor();
    await button('New note').tap();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content') && !document.activeElement.closest('[inert]'));
    await page.keyboard.insertText('Review');
    await page.keyboard.press('Enter');
    await page.keyboard.insertText('- [ ] Check the layout');
    await button('Back to library').tap();
    const note = button('设计/Review.md');
    await note.waitFor();
    await select('Checklists');
    assert.ok(await note.isVisible() && !await sample.isVisible());
    const search = page.getByRole('searchbox');
    await search.fill('no such note');
    await page.getByText('No matching notes').waitFor();
    await search.press('Escape');
    assert.equal(await search.inputValue(), '');
    await select('All notes');
    await button('Sort notes').tap();
    await option('File name').tap();
    assert.equal(await page.locator('.mu-date-heading').count(), 0);
    assert.equal(await page.locator('.mu-card').count(), 2);
    await button('List').tap();
    assert.match(await note.locator('.mu-excerpt').evaluate(el => getComputedStyle(el, '::before').content), /设计/);
    await button('Cards').tap();
    await page.keyboard.press('/');
    await search.press('ArrowDown');
    const focused = () => page.evaluate(() => document.activeElement.getAttribute('aria-label'));
    const paths = await page.locator('.mu-card-open').evaluateAll(items => items.map(el => el.getAttribute('aria-label')));
    assert.equal(await focused(), paths[0]);
    await page.keyboard.press('ArrowDown');
    assert.equal(await focused(), paths[1]);
    await page.keyboard.press('ArrowUp');
    assert.equal(await focused(), paths[0]);
    await page.keyboard.press('Escape');
    assert.equal(await focused(), 'Search names or text');
    assert.equal(await page.locator('.mu-library').evaluate(el => el.getAnimations({subtree:true}).length), 0);
    assert.deepEqual(errors, []);
    console.log('PASS compact touch library → OpenUI example, saved view and appearance, folders, checklists, search, sort and reduced motion');
  } finally {
    await context.close();
  }
}

async function runTest() {
  await fs.access(path.join(output, 'app.js'));
  const temp = await fs.mkdtemp(path.join(os.tmpdir(), 'mu-web-sync-'));
  const folder = path.join(temp, 'notes');
  const env = {...process.env, HOME: temp, XDG_CONFIG_HOME: path.join(temp, 'config'), CFFIXED_USER_HOME: temp,
    MU_SYNC_TOKEN: token, MU_PUBLIC_URL: '', MU_SYNC_TOKEN_FILE: ''};
  const web = staticFiles();
  let host, browser, page;
  try {
    await fs.mkdir(folder);
    for (const name of ['mu-server', 'mu-sync']) {
      await run('go', ['build', '-o', path.join(temp, name), './cmd/' + name], {cwd: root});
    }
    const reservation = net.createServer();
    const port = await bind(reservation);
    await new Promise(resolve => reservation.close(resolve));
    const server = 'http://127.0.0.1:' + port;
    host = spawn(path.join(temp, 'mu-server'), ['-listen', '127.0.0.1:' + port, '-db', path.join(temp, 'test.db')],
      {env, stdio: ['ignore', 'ignore', 'inherit']});
    const headers = {Authorization:'Bearer ' + token};
    await waitUntil(async () => {
      if (host.exitCode !== null) throw new Error('The test sync server exited early.');
      return fetch(server + '/v1/notes', {headers}).then(res => res.ok, () => false);
    }, 'the authenticated notebook');
    const webOrigin = 'http://127.0.0.1:' + await bind(web);
    browser = await chromium.launch({headless: true, executablePath: process.argv[2], args: ['--mute-audio']});
    await checkLibrary(browser, webOrigin);
    const context = await browser.newContext();
    page = await context.newPage();
    const buttons = name => page.getByRole('button', {name, exact:true});
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    const openCloud = () => buttons('Cloud sync').click();
    const dialog = page.getByRole('dialog', {name:'Cloud sync'});
    const pressSync = async () => {
      await openCloud();
      const sync = dialog.getByRole('button', {name:'Sync now'});
      const oldButton = await sync.elementHandle();
      await sync.click();
      // The real command redraws the form after syncing and reading its status.
      await page.waitForFunction(el => !el.isConnected, oldButton);
      const message = (await dialog.getByRole('alert', {includeHidden:true}).textContent()).trim();
      assert.equal(message, '');
      await dialog.getByRole('button', {name:'Close'}).click();
    };
    await page.goto(webOrigin);
    await openCloud();
    await dialog.getByLabel('Server URL').fill(server);
    await dialog.getByLabel('Bearer token').fill(token);
    await dialog.getByRole('button', {name:'Connect', exact:true}).click();
    await dialog.getByRole('button', {name:'Sync now'}).waitFor();
    await dialog.getByRole('button', {name:'Close'}).click();

    const title = '双端同步', filename = title + '.md', filenameOnDisk = path.join(folder, filename);
    const openNote = async () => {
      await buttons(filename).click();
      await page.waitForFunction(name => location.hash === '#note=' + encodeURIComponent(name), filename);
    };
    const original = '# ' + title + '\n网页输入。';
    await buttons('New note').click();
    const body = page.getByLabel('Note body');
    await body.waitFor();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content') && !document.activeElement.closest('[inert]'));
    await page.keyboard.insertText(title);
    await page.keyboard.press('Enter');
    await page.keyboard.insertText('网页输入。');
    await buttons('Back to library').click();
    await buttons(filename).waitFor();
    await pressSync();
    const syncNative = () => run(path.join(temp, 'mu-sync'), ['-dir', folder, '-server', server], {env});
    await syncNative();
    assert.equal(await fs.readFile(filenameOnDisk, 'utf8'), original);
    console.log('PASS browser edit → Go server → native Markdown folder');

    const external = original + '\n来自桌面。';
    await fs.writeFile(filenameOnDisk, external);
    await syncNative();
    await pressSync();
    await openNote();
    const documentLines = () => body.locator('.cm-line').allTextContents();
    await waitUntil(async () => (await documentLines()).join('\n').includes('来自桌面。'), 'the desktop edit in the browser');
    await page.reload();
    await body.waitFor();
    assert.ok((await documentLines()).includes('来自桌面。'));
    console.log('PASS native edit → Go server → browser, persisted after refresh');

    await page.waitForFunction(() => !!navigator.serviceWorker.controller);
    await context.setOffline(true);
    const finalText = external + '离线续写。';
    await body.locator('.cm-line').last().click();
    await page.keyboard.press('End');
    await page.keyboard.insertText('离线续写。');
    await buttons('Back to library').click();
    await openNote();
    assert.ok((await documentLines()).includes('来自桌面。离线续写。'));
    const reloaded = await page.reload();
    assert.ok(reloaded?.fromServiceWorker(), 'The offline navigation must use the cached app.');
    await body.waitFor();
    assert.ok((await documentLines()).includes('来自桌面。离线续写。'));
    const remoteText = () => fetch(server + '/v1/note?path=' + encodeURIComponent(filename), {headers}).then(res => res.text());
    assert.equal(await remoteText(), external);
    await context.setOffline(false);
    await waitUntil(async () => await remoteText() === finalText, 'automatic sync after reconnect', 40000);
    await syncNative();
    assert.equal(await fs.readFile(filenameOnDisk, 'utf8'), finalText);
    console.log('PASS offline edit → full offline reload → automatic sync after reconnect → native Markdown folder');

    await context.setOffline(true);
    await body.locator('.cm-line').last().click();
    await page.keyboard.press('End');
    await page.keyboard.insertText('网页分支。');
    await buttons('Back to library').click();
    await buttons(filename).waitFor();
    const nativeVersion = finalText + '桌面分支。';
    await fs.writeFile(filenameOnDisk, nativeVersion);
    await syncNative();
    await context.setOffline(false);
    let conflict;
    await waitUntil(async () => {
      const manifest = await (await fetch(server + '/v1/notes', {headers})).json();
      conflict = Object.keys(manifest.notes).find(name => name !== filename);
      return !!conflict;
    }, 'both versions of concurrent offline edits', 40000);
    await syncNative();
    assert.equal(await fs.readFile(filenameOnDisk, 'utf8'), nativeVersion);
    assert.equal(await fs.readFile(path.join(folder, conflict), 'utf8'), finalText + '网页分支。');
    assert.deepEqual(errors, []);
    console.log('PASS concurrent offline changes preserve both exact versions on the native client');

    // Use the exact example returned to a real MCP client. Nothing here writes to a user's notebook.
    async function tool(name, args) {
      const res = await fetch(server + '/mcp', {method:'POST',
        headers:{...headers, 'Content-Type':'application/json', Accept:'application/json, text/event-stream'},
        body:JSON.stringify({jsonrpc:'2.0', id:1, method:'tools/call', params:{name, arguments:args}})});
      assert.equal(res.status, 200);
      const {result, error} = await res.json();
      assert.ok(!error && result && !result.isError, JSON.stringify(error ?? result?.content));
      return JSON.parse(result.content[0].text);
    }
    const spec = await tool('get_agui_spec', {});
    const componentNote = 'Weekly update.md';
    await tool('write_note', {path:componentNote, content:spec.example});
    await pressSync();
    await buttons(componentNote).click();
    const card = body.locator('.mu-agui-card');
    await card.getByRole('heading', {name:'Release checklist'}).waitFor();
    assert.equal(await card.getByRole('cell', {name:'Pending'}).count(), 1);
    await card.locator('summary').click();
    assert.ok(await card.getByText('Review the release notes.').isVisible());
    await buttons('View source').click();
    const titleLine = body.locator('.cm-line').filter({hasText:'title = Heading'});
    await titleLine.click();
    await page.keyboard.press('End');
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.insertText(' v2');
    await page.keyboard.press('Escape');
    await card.getByRole('heading', {name:'Release checklist v2'}).waitFor();
    await buttons('Back to library').click();
    await pressSync();
    const saved = await tool('read_note', {path:componentNote});
    assert.equal(saved.content, spec.example.replace('Release checklist', 'Release checklist v2'));
    await syncNative();
    assert.equal(await fs.readFile(path.join(folder, componentNote), 'utf8'), saved.content);
    await tool('write_note', {path:componentNote, revision:saved.revision,
      content:saved.content.replace('Heading(', 'UnknownHeading(')});
    await pressSync();
    await buttons(componentNote).click();
    await body.locator('.mu-agui-error').waitFor();
    await buttons('View source').click();
    assert.ok((await documentLines()).some(line => line.includes('UnknownHeading')));
    assert.deepEqual(errors, []);
    console.log('PASS MCP catalog → Markdown write → interactive OpenUI → source edit → MCP and disk; invalid blocks remain editable');

    await buttons('Back to library').click();
    const diagramPath = 'Architecture.md';
    await tool('write_note', {path:diagramPath, content:spec.diagramExample});
    await pressSync();
    await buttons(diagramPath).click();
    const diagram = body.getByRole('img', {name:'Note sync'});
    await diagram.waitFor();
    assert.equal(await diagram.locator('rect').count(), 3);
    assert.equal(await diagram.locator('polyline').count(), 2);
    assert.ok(await diagram.getByText('sync', {exact:true}).isVisible());
    await buttons('View source').click();
    await body.locator('.cm-line').filter({hasText:'client = DiagramNode'}).click();
    await page.keyboard.press('End');
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.press('ArrowLeft');
    await page.keyboard.insertText(' v2');
    await page.keyboard.press('Escape');
    await diagram.getByText('Editor v2', {exact:true}).waitFor();
    await buttons('Back to library').click();
    await pressSync();
    const updated = await tool('read_note', {path:diagramPath});
    assert.equal(updated.content, spec.diagramExample.replace('"Editor"', '"Editor v2"'));
    const rewire = updated.content.replace('DiagramEdge("client", "server"', 'DiagramEdge("client", "disk"');
    await tool('write_note', {path:diagramPath, revision:updated.revision, content:rewire});
    await pressSync();
    await buttons(diagramPath).click();
    await diagram.waitFor();
    assert.match(await diagram.locator('desc').textContent(), /Editor v2 → sync → Notebook/);
    await buttons('Back to library').click();
    const latest = await tool('read_note', {path:diagramPath});
    await tool('write_note', {path:diagramPath, revision:latest.revision,
      content:rewire.replace('DiagramEdge("client", "disk"', 'DiagramEdge("client", "missing"')});
    await pressSync();
    await buttons(diagramPath).click();
    await body.getByText(/must connect two declared node ids/).waitFor();
    assert.deepEqual(errors, []);
    console.log('PASS MCP diagram DSL → SVG nodes and arrows → edit node source → sync → reroute edge; invalid endpoint is editable');

    await buttons('Back to library').click();
    const report = 'Reports/Release overview.md';
    const created = await tool('write_openui', {path:report, title:'Release overview', source:spec.sourceExample});
    await pressSync();
    await buttons('OpenUI').click();
    const preview = buttons(report).locator('.mu-agui-preview');
    await preview.waitFor();
    assert.deepEqual(await preview.locator('.mu-agui-preview-metrics strong').allTextContents(), ['18', '4', '2']);
    assert.ok(!(await buttons(report).innerText()).includes('root = '));
    await page.keyboard.press('/');
    const search = page.getByRole('searchbox');
    await search.fill('Tasks shipped this week');
    assert.equal(await page.locator('.mu-card').count(), 1);
    await search.press('Enter');
    const progress = body.getByRole('progressbar', {name:'Completion'});
    await progress.waitFor();
    assert.equal(await progress.getAttribute('value'), '75');
    const activity = body.getByRole('tab', {name:'Activity'});
    const next = body.getByRole('tab', {name:'Next steps'});
    await next.click();
    await body.getByText(/Review the final four changes/).waitFor();
    await next.press('ArrowLeft');
    assert.equal(await activity.getAttribute('aria-selected'), 'true');
    await body.getByText('Tasks shipped this week', {exact:true}).waitFor();
    assert.equal(await body.locator('.mu-agui-chart li').count(), 5);
    await context.setOffline(true);
    assert.ok((await page.reload()).fromServiceWorker());
    await progress.waitFor();
    await next.click();
    await body.getByText(/Review the final four changes/).waitFor();
    await context.setOffline(false);
    await buttons('Back to library').click();
    const appended = await tool('write_openui', {path:report, revision:created.revision,
      source:'root = Details("复盘", [TextContent("周五更新")])'});
    await assert.rejects(tool('write_openui', {path:report, revision:created.revision, source:spec.sourceExample}));
    await pressSync();
    await buttons(report).click();
    await progress.waitFor();
    await body.locator('summary').filter({hasText:'复盘'}).click();
    await body.getByText('周五更新').waitFor();
    const finalReport = await tool('read_note', {path:report});
    assert.equal(finalReport.revision, appended.revision);
    assert.equal(finalReport.content, '# Release overview\n\n```openui\n' + spec.sourceExample +
      '\n```\n\n```openui\nroot = Details("复盘", [TextContent("周五更新")])\n```');
    await syncNative();
    assert.equal(await fs.readFile(path.join(folder, report), 'utf8'), finalReport.content);
    assert.deepEqual(errors, []);
    console.log('PASS write_openui → library filter, preview and search → interactive dashboard offline → revision-checked append → native Markdown');
  } catch (error) {
    if (page && !page.isClosed()) {
      const visible = await page.locator('body').innerText({timeout:1000}).catch(() => '');
      console.error('Browser at', page.url(), visible.slice(0, 800).replaceAll(token, '[test token]'));
    }
    throw error;
  } finally {
    await browser?.close();
    if (host?.pid && host.exitCode === null && host.signalCode === null) {
      const exited = once(host, 'exit');
      host.kill('SIGTERM');
      await exited;
    }
    if (web.listening) await new Promise(resolve => web.close(resolve));
    await fs.rm(temp, {recursive:true, force:true});
  }
}

runTest().catch(error => { console.error(String(error.stack || error).replaceAll(token, '[test token]')); process.exitCode = 1; });
