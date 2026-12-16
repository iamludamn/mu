'use strict';

// python3 scripts/build-web.py --standalone
// NODE_PATH=/path/to/playwright-core/parent node scripts/test-web-sync.cjs /path/to/chromium
const {chromium} = require('playwright-core');
const assert = require('node:assert/strict');
const {spawn, execFile} = require('node:child_process');
const {randomBytes, createHash} = require('node:crypto');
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
function staticFiles(overrides = new Map()) {
  return http.createServer(async (req, res) => {
    try {
      const relative = decodeURIComponent(new URL(req.url, 'http://localhost').pathname.slice(1)) || 'index.html';
      if (relative.split('/').some(part => !part || part.startsWith('.')) || relative.includes('\\')) throw Error();
      const data = overrides.get(relative) ?? await fs.readFile(path.join(output, relative));
      res.writeHead(200, {'content-type':types[path.extname(relative)] || 'application/octet-stream'}).end(data);
    } catch { res.writeHead(404).end(); }
  });
}

async function checkMarkdownExport(page, expected) {
  const click = name => page.getByRole('button', {name, exact:true}).click();
  await click('Switch notes');
  await page.getByRole('menuitem', {name:'Markdown with images…'}).click();
  const dialog = page.getByRole('dialog', {name:'Markdown with images'});
  await dialog.getByText(/rendered as PNG|No renderable HTML|^HTML block \d/).waitFor();
  assert.ok(await dialog.getByRole('button', {name:'Download ZIP'}).isEnabled(), await dialog.innerText());
  await click('Copy Markdown');
  await dialog.getByText('Markdown copied.').waitFor();
  const copied = await page.evaluate(() => window.copies.at(-1));
  const download = page.waitForEvent('download');
  await click('Download ZIP');
  const {unzipSync} = require('node:module').createRequire(path.join(root, 'internal/webeditor/package.json'))('fflate');
  const files = unzipSync(await fs.readFile(await (await download).path()));
  const text = Buffer.from(files['note.md']).toString();
  const paths = Object.keys(files).filter(name => name !== 'note.md');
  assert.equal(paths.length, expected);
  let inline = text;
  for (const name of paths) {
    assert.match(name, /^images\/mu-\d+\.png$/);
    assert.ok(text.includes('](' + name + ')'));
    const data = 'data:image/png;base64,' + Buffer.from(files[name]).toString('base64');
    inline = inline.replace('](' + name + ')', '](' + data + ')');
    const visible = await page.evaluate(async url => {
      const img = new Image();
      img.src = url;
      await img.decode();
      const canvas = document.createElement('canvas');
      canvas.width = img.width;
      canvas.height = img.height;
      const ctx = canvas.getContext('2d');
      ctx.drawImage(img, 0, 0);
      const pixels = ctx.getImageData(0, 0, img.width, img.height).data;
      return img.width === 1392 && pixels.some((v, i) => i % 4 === 0 && v < 180 && pixels[i + 3] > 0);
    }, data);
    assert.ok(visible, 'Expected visible text or lines at double density');
  }
  assert.equal(copied, inline);
  await dialog.getByRole('button', {name:'Close'}).click();
  return text;
}

async function checkDocumentBlocks(browser, origin) {
  // Render the skill's actual examples as a single note so docs and presets
  // cannot silently diverge. Use isolated browser storage, as in the sync test.
  const guide = await fs.readFile(path.join(root, 'skills/mu-html/references/blocks.md'), 'utf8');
  const groups = [...guide.matchAll(/^```html\n([^]*?)\n```/gm)].map(match => match[1]);
  assert.equal(groups.length, 3);
  const page = await browser.newPage({viewport:{width:1120, height:2200}});
  try {
    await page.goto(origin);
    await page.getByRole('button', {name:'New note', exact:true}).click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    const notes = groups.map(group => '```mu-html height=480\n<div class="flow">\n' + group + '\n</div>\n```');
    const caption = '> ' + '每一行列出执行方、处理逻辑和外部依赖。'.repeat(5) + '\n> 按行横读。';
    await page.keyboard.insertText('Document blocks\n\n执行方与依赖对照表\n\n' + caption + '\n\n' + notes.join('\n\n') + '\n');
    await page.getByLabel('Note body').blur();
    const frames = page.locator('.mu-html-preview iframe');
    await frames.nth(2).contentFrame().locator('.columns').waitFor();
    for (const width of [1120, 390]) {
      await page.setViewportSize({width, height:2200});
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
      for (const item of await frames.all()) {
        assert.equal(await item.getAttribute('sandbox'), '');
        assert.ok(await item.contentFrame().locator('.flow').evaluate(group =>
          group.offsetHeight <= innerHeight && document.documentElement.scrollWidth <= innerWidth));
      }
      const quote = page.locator('.mu-md-quote');
      assert.equal(await quote.count(), 2);
      assert.ok(await quote.evaluateAll(rows => {
        const prose = document.querySelector('.cm-line.mu-prose-line');
        const body = prose.getBoundingClientRect();
        const range = new Range();
        range.selectNodeContents(rows[0]);
        const lines = [...range.getClientRects()].filter(rect => rect.width > 0);
        return lines.length > 1 && lines.every(r => Math.abs(r.left - body.left) < 1) &&
          rows.every(row => {
            const style = getComputedStyle(row), box = row.getBoundingClientRect();
            return Math.abs(box.right - body.right) < 1 && style.font === getComputedStyle(prose).font &&
              style.color.endsWith('/ 0.6)') && style.borderWidth === '0px' &&
              style.backgroundColor === 'rgb(255, 255, 255)';
          });
      }), 'Wrapped quotes align with prose and use translucent text on white');
      const numbers = frames.nth(0).contentFrame();
      assert.equal(await numbers.locator('.bars progress').evaluate(el => el.position), .7);
      const metrics = await numbers.locator('.metrics').evaluate(el => ({
        display:getComputedStyle(el).display,
        height:el.offsetHeight,
        note:getComputedStyle(el.querySelector('small')).lineHeight,
      }));
      assert.deepEqual(metrics, {display:'grid', height:width > 480 ? 102 : 98, note:'22px'});
      assert.equal(await numbers.locator('.facts dd > small').evaluate(el => getComputedStyle(el).display), 'block');
      const events = frames.nth(1).contentFrame();
      assert.equal(await events.locator('.trace li').evaluate(el => getComputedStyle(el).display), 'grid');
      const key = frames.nth(2).contentFrame().locator('.identifier');
      assert.equal(await key.locator('wbr').count(), 3);
      assert.ok(await key.evaluate(el => getComputedStyle(el).overflowWrap === 'anywhere' &&
        el.scrollWidth <= el.clientWidth && el.textContent === 'archive.recording.transcript.source_revision'));
      const columns = frames.nth(2).contentFrame().locator('.columns');
      assert.equal(await columns.evaluate(el => el.firstElementChild.offsetTop === el.lastElementChild.offsetTop), width > 480);
    }
    await page.getByRole('button', {name:'Back to library'}).click();
    await page.getByRole('button', {name:'New note', exact:true}).click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    await page.setViewportSize({width:1120,height:800});
    await page.keyboard.insertText('Blank export\n\n```mu-html\n<script>throw Error()</script>\n```\n');
    assert.equal(await page.getByRole('button', {name:'Command palette'}).count(), 0);
    await page.keyboard.press('Control+k');
    await page.getByRole('button', {name:'Markdown with images…'}).click();
    await page.getByText(/HTML block 1 .*No visible pixels/).waitFor();
    assert.ok(await page.getByRole('button', {name:'Download ZIP'}).isDisabled());
    assert.ok(await page.getByRole('button', {name:'Copy Markdown'}).isDisabled());
    console.log('PASS Mu document patterns from the skill, numeric semantics and column reflow');
  } finally {
    await page.close();
  }
}

function textPoint(locator, offset) {
  return locator.evaluate((el, n) => {
    const walker = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    let text = walker.nextNode();
    while (n > text.length) { n -= text.length; text = walker.nextNode(); }
    const range = new Range();
    range.setStart(text, n);
    range.collapse(true);
    const rect = range.getBoundingClientRect();
    return [rect.left, rect.top + rect.height / 2];
  }, offset);
}

async function checkEditingGeometry(browser, origin) {
  const page = await browser.newPage({viewport:{width:540, height:1100}});
  try {
    await page.goto(origin);
    await page.getByRole('button', {name:'New note', exact:true}).click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    const url = 'https://example.org/' + 'abcdef/'.repeat(17);
    await page.keyboard.insertText('Geometry\n\n## 标题\n\n- Item\n- [ ] Task\n\n> Quote\n\n' +
      '| 左 | 中 | 右 |\n| --- | :---: | ---: |\n| 测试甲 | 测试乙 | 测试丙 |\n\n' +
      '```js\nlet x = 1\n```\n\n前文 `inline` **后文**\n\n参考 [链接](' + url + ') end\n\n---\n\n结束');
    const body = page.locator('.cm-content');
    const frame = () => page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    const rows = async () => {
      await frame();
      return page.locator('.cm-line').evaluateAll(lines => lines.map(l => l.getBoundingClientRect().top));
    };
    const cells = page.locator('.mu-table-cell');
    await cells.nth(5).waitFor();
    assert.ok(await page.locator('.mu-table-row:not(.mu-table-separator)').evaluateAll(rows => {
      const [head, body] = rows.map(row => getComputedStyle(row));
      return head.color !== body.color && Number(head.fontWeight) > Number(body.fontWeight) &&
        rows.every(row => getComputedStyle(row).borderWidth === '0px 0px 1px' &&
          [...row.querySelectorAll('.mu-table-cell')].every(cell => getComputedStyle(cell).borderWidth === '0px'));
    }), 'Tables use a distinct header and only horizontal row rules');
    await page.evaluate(() => document.fonts.ready.then(() => true));
    const cdp = await page.context().newCDPSession(page);
    for (const scale of [1, 1.25]) {
      await page.locator('.mu-editor-parent').evaluate((el, zoom) => el.style.zoom = zoom, scale);
      await page.locator('.cm-line:last-child').click();
      await frame();
      const base = await rows();
      assert.ok(await page.locator('.mu-md-h2').evaluate(el => {
        const style = getComputedStyle(el);
        const above = parseFloat(style.paddingTop) + el.previousElementSibling.offsetHeight;
        const below = parseFloat(style.paddingBottom) + el.nextElementSibling.offsetHeight;
        return above >= 2 * below && below > 0;
      }), 'Section heading sits closer to its content than to the previous paragraph');
      await page.keyboard.press('ControlOrMeta+a');
      assert.deepEqual(await rows(), base, 'selecting across a link must not expand the URL');
      await page.locator('.cm-line:last-child').click();
      const code = page.locator('.mu-md-inline-code');
      assert.equal(await page.locator('.cm-content .mu-md-strong').first().evaluate(el => getComputedStyle(el).fontWeight), '600');
      assert.ok(await code.evaluate(el => {
        const style = getComputedStyle(el);
        return style.fontFamily.includes('monospace') && style.backgroundColor === 'rgb(245, 245, 245)' && style.borderWidth === '0px';
      }), 'Inline code uses a light background without a border');
      const point = await textPoint(code, 3);
      await page.mouse.click(...point);
      await frame();
      assert.deepEqual(await textPoint(code, 3), point, 'inline code keeps its padding');
      for (let i = 3; i < 6; i++) {
        const cell = cells.nth(i);
        const [x,y] = await textPoint(cell, 1);
        await page.mouse.click(x, y);
        await frame();
        const [editedX, editedY] = await textPoint(cell, 2); // Includes the Markdown space.
        assert.ok(Math.abs(editedX - x) < 1 && Math.abs(editedY - y) < 1, 'cell label stays aligned');
      }
      const widths = () => cells.evaluateAll(nodes => nodes.map(n => n.getBoundingClientRect().width));
      const before = await widths();
      await cdp.send('Input.imeSetComposition', {text:'zh', selectionStart:2, selectionEnd:2});
      await frame();
      assert.deepEqual(await widths(), before);
      await cdp.send('Input.insertText', {text:'中'});
      assert.deepEqual(await rows(), base);
      assert.deepEqual(await widths(), before);
      assert.match(await cells.nth(5).innerText(), /中/);
      await page.keyboard.press('ControlOrMeta+z');
      await frame();
      await page.locator('.cm-line').filter({hasText:'参考'}).click();
      await page.keyboard.press('End');
      for (let i = 0; i < 6; i++) await page.keyboard.press('ArrowLeft');
      await page.locator('.mu-md-url').waitFor();
      const source = await rows();
      await body.blur();
      assert.deepEqual(await rows(), source);
      await body.focus();
      assert.deepEqual(await rows(), source);
    }
    await page.keyboard.press('ControlOrMeta+a');
    await page.keyboard.insertText('Long\n\n' + 'Paragraph 中文 mixed text\n'.repeat(180));
    const scroller = page.locator('.cm-scroller');
    await scroller.evaluate(s => s.scrollTop = s.scrollHeight / 2);
    await frame();
    const [x,y] = await scroller.evaluate(s => {
      const top = s.getBoundingClientRect().top;
      const r = [...s.querySelectorAll('.mu-prose-line')].map(l => l.getBoundingClientRect()).find(r => r.top > top + 8);
      return [r.left + 30, r.top + r.height / 2];
    });
    await page.mouse.click(x,y);
    const scroll = () => scroller.evaluate(s => s.scrollTop);
    const before = await scroll();
    await page.keyboard.type('x');
    await page.keyboard.press('ArrowDown');
    await page.keyboard.press('ArrowUp');
    await frame();
    assert.equal(await scroll(), before, 'typing and moving between visible rows must not recenter the page');
    console.log('PASS editing geometry, table IME, source focus, selection and long-document scrolling');
  } finally {
    await page.close();
  }
}

async function checkTextSelection(browser, origin) {
  const page = await browser.newPage({viewport:{width:800, height:800}});
  try {
    await page.goto(origin);
    await page.getByRole('button', {name:'New note', exact:true}).click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    const long = '一段需要自动换行的中文文字'.repeat(6);
    await page.keyboard.insertText('Selection\n\n| A | B |\n| --- | --- |\n| abcdefgh | ijklmnop |\n' +
      '| **bold** word | a\\|b<br>line two |\n| ' + long + ' | end |\n\n> Quote\n\nAfter');
    await page.locator('.mu-table-cell').nth(7).waitFor();
    await page.evaluate(() => document.fonts.ready.then(() => true));
    const frame = () => page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    const point = (cell, offset) => textPoint(page.locator('.mu-table-cell').nth(cell), offset);
    async function drag(start, end, expected, count) {
      await page.mouse.move(...start);
      await page.mouse.down();
      await page.mouse.move(...end, {steps:8});
      await page.mouse.up();
      await frame();
      // Exercise CodeMirror's clipboard handler without replacing the user's clipboard.
      const result = await page.evaluate(() => {
        const clipboardData = new DataTransfer();
        document.querySelector('.cm-content').dispatchEvent(new ClipboardEvent('copy', {clipboardData, bubbles:true, cancelable:true}));
        const marks = [...document.querySelectorAll('.mu-selected-text')].map(el => el.getBoundingClientRect());
        return {text:clipboardData.getData('text/plain'), marks};
      });
      assert.equal(result.text, expected);
      assert.equal(result.marks.length, count);
      for (const [x, y] of [start, end]) {
        assert.ok(result.marks.some(r => Math.abs((r.top + r.bottom) / 2 - y) < 3 &&
          Math.min(Math.abs(r.left - x), Math.abs(r.right - x)) < 2), 'highlight follows selected glyphs');
      }
    }
    for (const zoom of [1, 1.25]) {
      await page.locator('.mu-editor-parent').evaluate((el, scale) => el.style.zoom = scale, zoom);
      await page.locator('.cm-line:last-child').click();
      await frame();
      const a = await point(2, 2), b = await point(3, 4);
      await drag(a, await point(2, 6), 'cdef', 1);
      await drag(a, b, 'cdefgh | ijkl', 2);
      await drag(b, a, 'cdefgh | ijkl', 2);
      await drag(b, await point(4, 2), 'mnop |\n| **bo', 2);
      await drag(await point(4, 1), await point(5, 6), 'old** word | a\\|b<br>li', 3);
      const rows = await page.locator('.mu-table-cell').nth(6).evaluate(el => {
        const range = new Range();
        range.selectNodeContents(el.firstChild);
        return range.getClientRects().length;
      });
      assert.ok(rows > 1);
      await drag(await point(6, 1), await point(6, long.length - 1), long.slice(1, -1), rows);
    }
    await drag(await point(2, 2), await point(2, 6), 'cdef', 1);
    await page.keyboard.insertText('TEST');
    assert.equal((await page.locator('.mu-table-cell').nth(2).innerText()).trim(), 'abTESTgh');
    await page.mouse.click(...await point(2, 4));
    await page.keyboard.insertText('X');
    assert.equal((await page.locator('.mu-cell-editing').innerText()).trim(), 'abTXESTgh');
    await drag(await point(2, 3), await point(2, 7), 'TXES', 1);
    await page.keyboard.press('Tab');
    await page.keyboard.insertText('Next');
    assert.equal((await page.locator('.mu-cell-editing').innerText()).trim(), 'Next');
    await page.keyboard.press('ControlOrMeta+a');
    await frame();
    assert.ok(await page.locator('.mu-md-quote').evaluate(el => {
      const range = new Range();
      range.selectNodeContents(el);
      const rect = range.getBoundingClientRect();
      return [...document.querySelectorAll('.mu-selected-text')].some(mark => {
        const r = mark.getBoundingClientRect();
        return Math.abs(r.left - rect.left) < 1 && Math.abs(r.right - rect.right) < 1 &&
          Math.abs(r.top + r.bottom - rect.top - rect.bottom) < 4;
      });
    }), 'quote highlight excludes block padding');
    console.log('PASS table text selection, reverse drag, copy, wrapping, zoom and click-to-edit');
  } finally {
    await page.close();
  }
}

async function checkTableComments(browser, origin) {
  const page = await browser.newPage({viewport:{width:960, height:730}});
  try {
    await page.goto(origin);
    await page.getByRole('button', {name:'New note', exact:true}).click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    await page.keyboard.insertText('候选架构决策记录（ADR）\n\n' +
      '| ADR | 业务场景与约束 | 推导的设计决策 | 代价或验证点 |\n| --- | --- | --- | --- |\n' +
      '| 001 | 员工与 Agent 共用同一邮箱 | 独立协议接入服务 | 权限传递、API 边界 |\n' +
      '| 002 | 消息投递 | **多端**同步 | 验证 |\n\n> 引用内容\n\n- 其他文字 [链接内容](https://example.org)\n\n普通段落测试内容\n\n结束');
    const cells = page.locator('.mu-table-cell');
    await cells.nth(11).waitFor();
    await page.evaluate(() => document.fonts.ready.then(() => true));
    const frame = () => page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    const geometry = () => cells.evaluateAll(nodes => nodes.map(node => {
      const r = node.getBoundingClientRect();
      return [r.left, r.top, r.width, r.height];
    }));
    await frame();
    const grid = await geometry();
    const clear = async () => {
      await page.locator('.cm-line:last-child').click();
      await frame();
      assert.equal(await page.locator('.mu-selected-text').count(), 0);
      assert.deepEqual(await geometry(), grid);
    };
    const point = (i, n) => textPoint(cells.nth(i), n);
    const drag = async (start, end, count) => {
      await page.mouse.move(...start);
      await page.mouse.down();
      await page.mouse.move(...end, {steps:8});
      await page.mouse.up();
      await save(count);
    };
    const save = async count => {
      await frame();
      const selected = await page.locator('.mu-selected-text').evaluateAll(nodes => nodes.map(n => n.getBoundingClientRect()));
      assert.ok(selected.length);
      await page.keyboard.press('Control+Shift+m');
      const field = page.getByRole('textbox', {name:'写下评论'});
      await field.fill('确认这处决定');
      await field.press('Control+Enter');
      await field.waitFor({state:'detached'});
      await page.locator('.mu-comment-highlight').nth(count - 1).waitFor();
      await frame();
      assert.deepEqual(await geometry(), grid, 'comment must not split a flex cell');
      const marks = await page.locator('.mu-comment-highlight').evaluateAll(nodes => nodes.map(n => n.getBoundingClientRect()));
      assert.equal(marks.length, count);
      for (const r of selected) assert.ok(marks.some(m => Math.abs(m.left - r.left) < 1 &&
        Math.abs(m.right - r.right) < 1 && Math.abs(m.top - r.top) < 1), 'comment follows selected text');
      await clear();
      assert.equal(await page.locator('.mu-comment-highlight').count(), count);
    };
    // Enter source editing first. The surrounding spaces are outside the quote.
    await page.mouse.click(...await point(2, 2));
    await frame();
    await drag(await point(2, 1), await point(2, 8), 1);
    await drag(await point(7, 2), await point(6, 2), 3);
    await drag(await point(10, 1), await point(10, 3), 4);
    await page.mouse.click(...await point(2, 3));
    await frame();
    assert.deepEqual(await geometry(), grid);
    assert.equal(await page.locator('.mu-cell-editing').count(), 1);
    await clear();
    // Select just the middle of a link label, then let it collapse into a widget.
    await page.locator('.mu-md-list').click();
    await page.keyboard.press('End');
    for (let n = 0; n < 32; n++) {
      await page.keyboard.press('ArrowLeft');
      if (await page.evaluate(() => getSelection().focusNode.textContent === '链接内容' && getSelection().focusOffset === 3)) break;
    }
    await page.keyboard.press('Shift+ArrowLeft');
    await page.keyboard.press('Shift+ArrowLeft');
    assert.equal(await page.evaluate(() => getSelection().toString()), '接内');
    await save(5);
    assert.ok(await page.locator('a.mu-link-target').evaluate(link => {
      const range = new Range();
      range.setStart(link.firstChild, 1);
      range.setEnd(link.firstChild, 3);
      const r = range.getBoundingClientRect();
      return [...document.querySelectorAll('.mu-comment-highlight')].some(mark => {
        const m = mark.getBoundingClientRect();
        return Math.abs(m.left - r.left) < 1 && Math.abs(m.right - r.right) < 1;
      });
    }), 'preview link retains only the commented part of its label');
    const prose = page.getByText('普通段落测试内容', {exact:true});
    await drag(await textPoint(prose, 2), await textPoint(prose, 6), 6);
    assert.ok((await page.locator('.mu-timeline').textContent()).includes('「段落测试」'));
    await page.keyboard.press('Control+Backslash');
    const row = page.locator('.mu-timeline article').nth(1);
    await row.locator('p').click();
    const located = page.locator('.mu-comment-located');
    await located.nth(1).waitFor();
    assert.equal(await located.count(), 2, 'multi-cell navigation highlights both cells');
    await row.getByRole('button', {name:'编辑',exact:true}).click();
    await row.locator('textarea').fill('跨单元格补充');
    await row.getByRole('button',{name:'保存',exact:true}).click();
    await row.getByText('跨单元格补充',{exact:true}).waitFor();
    assert.equal(await page.locator('.mu-timeline article').count(), 5);
    console.log('PASS comment highlights in headers, across cells, in formatted cells, preview links and subsequent prose');
  } finally {
    await page.close();
  }
}

async function checkHTMLComments(browser, origin) {
  const page = await browser.newPage({viewport:{width:1120, height:850}});
  try {
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    const block = '```mu-html height=130\n<figure class="uml"><article class="component">服务</article>' +
      '<div class="edge dependency"><span>写入</span></div><article class="component">缓存</article></figure>\n```';
    const doc = '投递 😀\n\n' + block + '\n\n第二个分片\n\n' + block + '\n\n结尾';
    const button = name => page.getByRole('button', {name, exact:true});
    await page.goto(origin);
    await button('New note').click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    await page.keyboard.insertText(doc);
    await page.getByLabel('Note body').blur();
    const frames = page.locator('.mu-html-preview iframe');
    const buttons = button('评论整个 HTML 块');
    const field = page.getByLabel('写下评论');
    const marks = page.locator('.mu-block-highlight');
    const geometry = () => frames.evaluateAll(items => items.map(item => item.getBoundingClientRect().toJSON()));
    await frames.nth(1).contentFrame().locator('figure').waitFor();
    await page.evaluate(() => document.fonts.ready);
    const before = await geometry();
    await buttons.nth(1).click();
    await field.fill('第二处');
    await field.press('Control+Enter');
    await marks.waitFor();
    assert.deepEqual(await geometry(), before);
    assert.deepEqual(await marks.boundingBox(), await frames.nth(1).boundingBox());
    await buttons.nth(1).click();
    assert.equal(await field.inputValue(), '第二处');
    await field.fill('第二处\n补充');
    await button('保存').click();
    await field.waitFor({state:'detached'});
    await buttons.first().click();
    assert.equal(await field.inputValue(), '');
    await field.fill('第一处');
    await button('发送').click();
    await marks.nth(1).waitFor();
    await page.reload();
    await marks.nth(1).waitFor();
    await button('事件流').click();
    const rows = page.locator('.mu-timeline article');
    assert.deepEqual(await rows.locator('p').allInnerTexts(), ['第二处\n补充', '第一处']);
    await rows.first().locator('p').click();
    const located = page.locator('.mu-block-highlight.mu-comment-located');
    await located.waitFor();
    await page.waitForFunction(() => {
      const rect = document.querySelectorAll('.mu-html-preview iframe')[1].getBoundingClientRect();
      const target = document.querySelector('.mu-block-highlight.mu-comment-located')?.getBoundingClientRect();
      return target && Math.abs(target.top - rect.top) < 1 && Math.abs(target.width - rect.width) < 1;
    });
    await button('事件流').click();
    await page.setViewportSize({width:390, height:800});
    await buttons.first().click();
    assert.equal(await field.inputValue(), '第一处');
    await field.press('Escape');
    await button('Edit HTML').first().click();
    await button('Preview HTML').click();
    await marks.nth(1).waitFor();
    assert.equal(await frames.count(), 2);
    for (const frame of await frames.all()) assert.equal(await frame.getAttribute('sandbox'), '');
    assert.deepEqual(errors, []);
    console.log('PASS repeated rendered HTML comments, edit, reload, locate, narrow controls and sandbox');
  } finally {
    await page.close();
  }
}

async function checkComments(browser, origin) {
  const context = await browser.newContext();
  try {
    const page = await context.newPage();
    page.setDefaultTimeout(5000);
    const button = name => page.getByRole('button', {name, exact:true});
    await page.goto(origin);
    await button('New note').click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    await page.keyboard.insertText('重复 😀 重复');
    const field = page.getByRole('textbox', {name:'写下评论'});
    const reopen = async expected => {
      await page.keyboard.press('Control+Shift+m');
      assert.equal(await field.inputValue(), expected);
    };
    await page.keyboard.press('Shift+ArrowLeft');
    await page.keyboard.press('Shift+ArrowLeft');
    await page.locator('.mu-comment-trigger').click();
    const h = (await field.boundingBox()).height;
    await field.fill('第一行');
    await field.press('Enter');
    await page.keyboard.insertText('第二行');
    assert.equal(await field.inputValue(), '第一行\n第二行');
    assert.ok((await field.boundingBox()).height > h);
    await field.dispatchEvent('keydown', {key:'Enter', ctrlKey:true, isComposing:true});
    assert.equal(await field.inputValue(), '第一行\n第二行');
    await field.press('Control+Enter');
    await field.waitFor({state:'detached'});
    await page.locator('.mu-comment-highlight').waitFor();
    await reopen('第一行\n第二行');
    await field.fill('取消\n'.repeat(16));
    assert.ok(await field.evaluate(el => el.scrollHeight > el.clientHeight));
    await field.press('Escape');
    await reopen('第一行\n第二行');
    await field.fill('更新\n补充');
    await button('保存').click();
    await field.waitFor({state:'detached'});
    await page.keyboard.press('Home');
    await page.keyboard.press('Shift+ArrowRight');
    await page.keyboard.press('Shift+ArrowRight');
    await reopen('');
    await field.fill('另一处');
    await field.press('Meta+Enter');
    await field.waitFor({state:'detached'});
    await page.keyboard.press('Control+Backslash');
    await page.locator('.mu-timeline article').nth(1).waitFor();
    assert.deepEqual(await page.locator('.mu-timeline article p').allInnerTexts(), ['更新\n补充', '另一处']);
    assert.equal(await page.locator('.mu-comment-highlight').count(), 2);
    const first = page.locator('.mu-timeline article').first();
    const comment = first.locator('p');
    const edit = first.getByRole('button', {name:'编辑', exact:true});
    const editor = first.getByRole('textbox', {name:'编辑评论'});
    // Dragging the body selects copyable text without activating navigation.
    await comment.hover(); // Wait for the panel slide to settle before measuring.
    await page.mouse.move(...await textPoint(comment, 0));
    await page.mouse.down();
    await page.mouse.move(...await textPoint(comment, 2), {steps:5});
    await page.mouse.up();
    assert.equal(await page.evaluate(() => getSelection().toString()), '更新');
    assert.equal(await page.locator('.mu-comment-located').count(), 0);
    await comment.click();
    const located = page.locator('.mu-comment-located');
    await located.waitFor();
    const secondQuote = await textPoint(page.locator('.cm-content'), 6);
    assert.ok(Math.abs((await located.boundingBox()).x - secondQuote[0]) < 2, 'locate the second copy');
    await edit.click();
    assert.equal(await editor.inputValue(), '更新\n补充');
    await editor.fill('不要保存');
    await editor.press('Escape');
    assert.equal(await comment.innerText(), '更新\n补充');
    await edit.click();
    await editor.fill('修改');
    await editor.press('Enter');
    const cdp = await context.newCDPSession(page);
    await cdp.send('Input.imeSetComposition', {text:'zhong',selectionStart:5,selectionEnd:5});
    await editor.dispatchEvent('keydown', {key:'Enter',ctrlKey:true,isComposing:true});
    await cdp.send('Input.insertText', {text:'中'});
    assert.equal(await editor.inputValue(), '修改\n中');
    await editor.press('Control+Enter');
    await editor.waitFor({state:'detached'});
    assert.deepEqual(await page.locator('.mu-timeline article p').allInnerTexts(), ['修改\n中', '另一处']);
    await edit.click();
    await editor.fill('  ');
    assert.equal(await first.getByRole('button', {name:'保存'}).isDisabled(), true);
    await first.getByRole('button', {name:'取消'}).click();
    assert.equal(await comment.innerText(), '修改\n中');
    // Standalone timelines are local. Load a saved batch like the desktop
    // timeline and check that its originals still resolve independently.
    await page.evaluate(() => new Promise((resolve, reject) => {
      const open = indexedDB.open('mu-web-notebook:' + new URL('.', location.href).pathname);
      open.onerror = () => reject(open.error);
      open.onsuccess = () => {
        const db = open.result, tx = db.transaction('events', 'readwrite');
        const cursor = tx.objectStore('events').openCursor();
        cursor.onsuccess = () => {
          const comments = cursor.result.value;
          const settles = comments.map(({id, version = 0}) => ({id, version}));
          cursor.result.update([...comments, {kind:'comment', author:'agent', id:'summary',
            body:'已统一修改。\n请看正文。', plainText:true, createdAt:new Date().toISOString(), settles}]);
        };
        tx.oncomplete = () => { db.close(); resolve(); };
        tx.onabort = () => { db.close(); reject(tx.error); };
      };
    }));
    await page.reload();
    await page.locator('.cm-content').waitFor();
    if (await page.locator('.mu-timeline').evaluate(el => el.hidden)) await page.keyboard.press('Control+Backslash');
    await page.getByText('已处理 2 条评论', {exact:true}).waitFor();
    assert.equal(await page.getByText('已处理', {exact:true}).count(), 2);
    assert.equal(await page.locator('.mu-timeline header button').count(), 0);
    await page.getByText('已统一修改。', {exact:false}).click();
    assert.equal(await located.count(), 0);
    await comment.click();
    await located.waitFor();
    assert.deepEqual(await page.locator('.mu-timeline article p').allInnerTexts(), ['修改\n中', '另一处', '已统一修改。\n请看正文。']);
    console.log('PASS one batch summary, read-only originals and individual locations');
    console.log('PASS sidebar text selection, duplicate anchor, multiline editing, cancel and IME');
    console.log('PASS multiline comments, IME guard, shortcuts, cancel, edit and distinct repeated quotes');
  } finally {
    await context.close();
  }
}

async function checkKeyboardSound(browser, origin) {
  const context = await browser.newContext();
  try {
    const page = await context.newPage();
    await page.addInitScript(() => {
      // Count live playback only. Each sound is synthesized offline first.
      const start = AudioBufferSourceNode.prototype.start;
      window.keySounds = 0;
      AudioBufferSourceNode.prototype.start = function(...args) {
        if (this.context instanceof AudioContext) window.keySounds++;
        return start.apply(this, args);
      };
    });
    await page.goto(origin);
    const button = name => page.getByRole('button', {name, exact:true});
    await button('Settings').click();
    await page.getByRole('menuitem', {name:'Keyboard sound', exact:true}).click();
    await page.getByRole('menuitemradio', {name:'Thocky', exact:true}).click();
    await button('New note').click();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
    const cdp = await context.newCDPSession(page);
    for (const mode of ['key', 'Process', 'composition only']) {
      await page.evaluate(() => window.keySounds = 0);
      let text = '';
      for (const key of 'zhong') {
        await sleep(35); // Space key presses beyond the audio debounce interval.
        const code = key.toUpperCase(), ime = mode === 'Process' && text.length > 0;
        const event = {key:ime ? 'Process' : key, code:'Key' + code, windowsVirtualKeyCode:ime ? 229 : code.charCodeAt(0)};
        if (mode !== 'composition only') await cdp.send('Input.dispatchKeyEvent', {...event, type:'rawKeyDown'});
        text += key;
        await cdp.send('Input.imeSetComposition', {text, selectionStart:text.length, selectionEnd:text.length});
        if (mode !== 'composition only') await cdp.send('Input.dispatchKeyEvent', {...event, type:'keyUp'});
      }
      assert.equal(await page.evaluate(() => window.keySounds), 5, mode);
      await sleep(35);
      await cdp.send('Input.insertText', {text:'中'});
      assert.equal(await page.evaluate(() => window.keySounds), 5, mode);
    }
    assert.equal((await page.locator('.cm-content').innerText()).trim(), '中中中');
    console.log('PASS keyboard sounds for pinyin, Process keys and preedit-only input without duplicate commit sounds');
  } finally {
    await context.close();
  }
}

async function checkLibrary(browser, origin) {
  const context = await browser.newContext({viewport:{width:390, height:844}, hasTouch:true, reducedMotion:'reduce', colorScheme:'dark'});
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const button = name => page.getByRole('button', {name, exact:true});
  const item = name => page.getByRole('menuitem', {name, exact:true});
  const option = name => page.getByRole('menuitemradio', {name, exact:true});
  const openSetting = async name => {
    await button('Settings').tap();
    await item(name).tap();
  };
  const select = async name => {
    await openSetting('Filter by folder');
    await option(name).tap();
  };
  try {
    await page.goto(origin);
    const create = button('New note');
    await create.waitFor();
    const controls = await page.locator('.mu-library button:visible').evaluateAll(items =>
      items.map(el => el.getAttribute('aria-label')));
    assert.deepEqual(controls, ['New folder', 'Settings', 'New note']);
    const search = page.getByRole('searchbox', {name:'Search notes by name or text'});
    const compactSearch = await search.boundingBox(), compactFolder = await button('New folder').boundingBox();
    const compactSettings = await button('Settings').boundingBox();
    assert.ok(compactSettings.y + compactSettings.height < compactSearch.y, 'Phone utilities sit above search');
    assert.ok(compactFolder.y === compactSettings.y && compactFolder.x + compactFolder.width < compactSettings.x && compactFolder.width >= 44);
    await button('Settings').tap();
    await item('Keyboard sound').waitFor();
    await item('Cloud sync').waitFor();
    assert.equal(await item('Open in browser').count(), 0);
    await page.keyboard.press('Home');
    await page.keyboard.press('ArrowRight');
    assert.equal(await option('Last modified').getAttribute('aria-checked'), 'true');
    await page.keyboard.press('ArrowLeft');
    assert.equal(await item('Appearance').count(), 0);
    await page.keyboard.press('Escape');
    assert.ok(await create.evaluate(el => el === el.parentElement.firstElementChild));
    await page.keyboard.press('Control+k');
    await page.locator('.mu-palette-results').getByRole('button', {name:'New note', exact:true}).tap();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content') && !document.activeElement.closest('[inert]'));
    await page.keyboard.insertText('Build notes');
    await page.keyboard.press('Enter');
    await page.keyboard.insertText('```sh\ngo test ./...\n```');
    await button('Dismiss keyboard').tap();
    await button('Dismiss keyboard').waitFor({state:'hidden'});
    await button('Back to library').tap();
    const sample = button('Build notes.md');
    await sample.locator('.mu-preview pre').waitFor();
    const sampleCard = page.locator('.mu-card').filter({has:sample});
    const tile = await create.boundingBox(), card = await sampleCard.boundingBox();
    assert.ok(Math.abs(tile.width / tile.height - .8) < .01 && tile.width <= 216);
    assert.ok(tile.x + tile.width < card.x && tile.y === card.y && Math.abs(tile.width - card.width) < 1,
      'The first note sits next to the + tile on a phone');
    await page.setViewportSize({width:320, height:568});
    const single = await create.boundingBox(), next = await sampleCard.boundingBox();
    assert.ok(single.y + single.height < next.y && single.x === next.x &&
      Math.abs(320 - single.width - 2 * single.x) < 1, 'A single column fills the narrowest screen evenly');
    await page.setViewportSize({width:1200, height:830});
    await page.locator('.mu-wordmark').evaluate(img => img.decode());
    const wide = await page.locator('.mu-library').evaluate(root => {
      const rect = selector => root.querySelector(selector).getBoundingClientRect();
      const logo = rect('.mu-wordmark'), settings = rect('[aria-label="Settings"]');
      const search = rect('.mu-search');
      const folder = rect('[aria-label="New folder"]');
      const first = rect('.mu-new-note'), note = rect('.mu-card'), grid = rect('.mu-card-grid');
      const row = [logo, search, folder, settings];
      return {
        header: logo.x === first.x && settings.right === grid.right &&
          Math.abs(search.x + search.width / 2 - (grid.x + grid.width / 2)) < 1,
        toolbar: row.every((box, i) => Math.abs(box.y + box.height / 2 - (search.y + search.height / 2)) < 1 &&
          (!i || row[i - 1].right < box.left)),
        grid: first.y === note.y && first.right < note.x && Math.abs(first.width - note.width) < 1,
        columns: getComputedStyle(root.querySelector('.mu-card-grid')).gridTemplateColumns.split(' ').length,
      };
    });
    assert.deepEqual(wide, {header:true, toolbar:true, grid:true, columns:5});
    await page.locator('.mu-search svg').tap();
    assert.ok(await search.evaluate(el => document.activeElement === el), 'The magnifier focuses search');
    await search.blur();
    await page.setViewportSize({width:390, height:844});
    assert.equal(await sample.locator('.mu-preview pre').innerText(), 'go test ./...');
    assert.equal(await sample.evaluate(el => el.firstChild === el.querySelector(".mu-card-title")), true,
      "The card starts with its title, without repeating the file name");
    const title = await sample.locator('.mu-card-title').boundingBox();
    const preview = await sample.locator('.mu-preview').boundingBox();
    const stamp = await sample.locator('time').boundingBox();
    const actions = await sampleCard.locator('.mu-card-more').boundingBox();
    assert.ok(title.y + title.height < preview.y && preview.y + preview.height < stamp.y);
    assert.ok(title.x === preview.x && title.x === stamp.x && stamp.x + stamp.width <= actions.x,
      'Title, preview and date share a left edge and leave room for the actions button');
    // Simulate a saved notebook from the version with a list view and color preferences.
    const savedSession = patch => page.evaluate(changes => new Promise((resolve, reject) => {
      const open = indexedDB.open('mu-web-notebook:' + new URL('.', location.href).pathname);
      open.onerror = () => reject(open.error);
      open.onsuccess = () => {
        const db = open.result, tx = db.transaction('meta', 'readwrite');
        const store = tx.objectStore('meta'), read = store.get('session');
        read.onsuccess = () => { if (changes) store.put({...read.result, ...changes}, 'session'); };
        tx.oncomplete = () => { db.close(); resolve(read.result); };
        tx.onabort = () => { db.close(); reject(tx.error); };
      };
    }), patch);
    await savedSession({appearance:'dark', list:true, order:0});
    await page.reload();
    await sample.locator('.mu-preview pre').waitFor();
    assert.equal(await page.locator('.mu-date-heading').count(), 0);
    assert.equal(await page.locator('.mu-library button[aria-label="List"], .mu-library button[aria-label="Cards"]').count(), 0);
    await search.focus();
    const colors = await sample.locator('.mu-card-stamp').evaluate(el => {
      const style = getComputedStyle(el);
      return [style.color, style.backgroundColor, style.accentColor, getComputedStyle(document.querySelector('.mu-search')).borderTopColor];
    });
    for (const color of colors) {
      const [r, g, b] = color.match(/\d+/g).map(Number);
      assert.ok(r === g && g === b, 'Expected neutral library and focus colors, got ' + color);
    }
    const restored = await sample.boundingBox();
    assert.ok(Math.abs(restored.width / restored.height - .8) < .01);
    const background = () => page.locator('.mu-card').evaluate(el => getComputedStyle(el).backgroundColor);
    assert.equal(await background(), 'rgb(255, 255, 255)');
    await page.emulateMedia({colorScheme:'light'});
    assert.equal(await background(), 'rgb(255, 255, 255)');
    await openSetting('Sort notes');
    await option('Last modified').tap();
    await page.getByText('Today', {exact:true}).waitFor();
    await page.evaluate(() => window.muFinishWindow());
    const saved = await savedSession();
    assert.equal(saved.order, 1);
    assert.ok(!('appearance' in saved || 'list' in saved));
    await button('New folder').tap();
    await page.getByLabel('Relative path').fill('设计');
    await button('Create').tap();
    const clear = button('Library');
    await clear.waitFor();
    assert.equal(await button('New folder').count(), 0);
    assert.match(await page.getByRole('navigation', {name:'Folder path'}).innerText(), /设计/);
    await create.tap();
    await page.waitForFunction(() => document.activeElement?.matches('.cm-content') && !document.activeElement.closest('[inert]'));
    await page.keyboard.insertText('Review');
    await page.keyboard.press('Enter');
    await page.keyboard.insertText('- [ ] Check the layout');
    await button('Back to library').tap();
    const note = button('设计/Review.md');
    await note.waitFor();
    assert.ok(await note.isVisible() && !await sample.isVisible());
    await clear.tap();
    await sample.waitFor();
    const stack = button('设计');
    await stack.locator('.mu-preview-check').waitFor();
    assert.equal(await stack.locator('.mu-folder-name').innerText(), '设计');
    assert.equal(await stack.locator('.mu-card-title').innerText(), 'Review');
    assert.equal(await stack.locator('.mu-folder-count').innerText(), '1 note');
    assert.equal(await note.count(), 0, 'A filed note is not also a card at the root');
    const cover = await stack.locator('.mu-stack').boundingBox(), paper = await sampleCard.boundingBox();
    const caption = await stack.locator('.mu-folder-name').boundingBox();
    assert.ok(caption.y >= cover.y + cover.height, 'The folder name is below the cover, outside the note');
    assert.ok(Math.abs(cover.width - paper.width) < 1 && Math.abs(cover.height - paper.height) < 1,
      'The folder cover and note use the same card dimensions');
    assert.ok(await stack.evaluate(el => {
      const stack = el.querySelector('.mu-stack');
      const layers = ['::before', '::after'].map(layer => getComputedStyle(stack, layer));
      return getComputedStyle(stack).overflow === 'visible' &&
        layers.every(style => style.content !== 'none' && style.pointerEvents === 'none') &&
        layers[0].transform !== layers[1].transform;
    }), 'Both back pages are distinct, unclipped and let the cover handle input');
    const pin = async (path, label = 'Pin') => {
      await button(path + ' actions').tap();
      await item(label).tap();
    };
    await stack.tap();
    await pin('设计/Review.md');
    await clear.tap();
    await pin('设计');
    await page.evaluate(() => window.muFinishWindow());
    assert.deepEqual((await savedSession()).pinned, ['设计/Review.md', '设计']);
    await page.reload();
    await stack.locator('.mu-pin').waitFor();
    assert.equal(await page.getByRole('heading', {name:'Pinned'}).count(), 0);
    assert.equal(await page.locator('.mu-card').count(), 1);
    await search.fill('Check the layout');
    await note.locator('.mu-pin').waitFor();
    assert.equal(await page.locator('.mu-folder').count(), 0);
    await search.fill('');
    await button('设计').tap();
    await note.waitFor();
    await page.getByRole('heading', {name:'Pinned'}).waitFor();
    assert.ok(!await sample.isVisible());
    await clear.tap();
    await button('设计 actions').tap();
    await item('Rename').tap();
    await page.getByLabel('Relative path').fill('设计组');
    await button('Save').tap();
    await button('设计组').locator('.mu-pin').waitFor();
    await button('设计组').tap();
    await button('设计组/Review.md').locator('.mu-pin').waitFor();
    await button('设计组/Review.md actions').tap();
    await item('Move to').tap();
    await item('Library root').tap();
    await button('设计组/Review.md').waitFor({state:'hidden'});
    await clear.tap();
    await button('Review.md').locator('.mu-pin').waitFor();
    assert.equal(await button('设计组').locator('.mu-folder-count').innerText(), '0 notes');
    assert.equal(await button('设计组').locator('.mu-folder-page').innerText(), '');
    assert.equal(await button('设计组').locator('.mu-folder-name').innerText(), '设计组');
    await button('Review.md actions').tap();
    await item('Move to').tap();
    await item('设计组').tap();
    await button('Review.md').waitFor({state:'hidden'});
    assert.equal(await button('设计组/Review.md').count(), 0);
    await button('设计组').tap();
    await button('设计组/Review.md').locator('.mu-pin').waitFor();
    await pin('设计组/Review.md', 'Unpin');
    await clear.tap();
    await pin('设计组', 'Unpin');
    await select('设计组');
    assert.ok(!await sample.isVisible());
    await search.fill('no such note');
    await page.getByText('No matching notes').waitFor();
    await search.press('Escape');
    assert.equal(await search.inputValue(), '');
    await select('All folders');
    await openSetting('Sort notes');
    await option('File name').tap();
    assert.equal(await page.locator('.mu-date-heading').count(), 0);
    assert.equal(await page.locator('.mu-card').count(), 1);
    await button('设计组').locator('.mu-preview-check').waitFor();
    assert.equal(await page.locator('.mu-card-grid > :first-child.mu-new-note').count(), 1);
    assert.equal(await page.locator('.mu-library').evaluate(el => el.getAnimations({subtree:true}).length), 0);
    await page.emulateMedia({reducedMotion:'no-preference'});
    await page.setViewportSize({width:320, height:568});
    const notes = page.locator('.mu-notes');
    const checkEdges = async (top, bottom) => page.waitForFunction(([top, bottom]) => {
      const frame = document.querySelector('.mu-notes');
      return Number(getComputedStyle(frame, '::before').opacity) === top &&
        Number(getComputedStyle(frame, '::after').opacity) === bottom;
    }, [top, bottom]);
    await notes.evaluate(el => el.scrollTop = 0);
    await checkEdges(0, 1);
    await notes.evaluate(el => el.scrollTop = 100);
    await checkEdges(1, 1);
    await notes.evaluate(el => el.scrollTop = el.scrollHeight);
    await checkEdges(1, 0);
    await page.setViewportSize({width:1200, height:830});
    await checkEdges(0, 0);
    const stackButton = button('设计组');
    await stackButton.tap();
    await button('设计组/Review.md').waitFor();
    assert.equal(await page.locator('.mu-flying-name').innerText(), '设计组');
    assert.ok(await page.locator('.mu-notes .mu-card').evaluate(el =>
      el.getAnimations().some(a => a.effect.getKeyframes().some(k => k.transform?.includes('translate')))));
    await clear.tap();
    await stackButton.waitFor();
    await page.locator('.mu-flight').waitFor({state:'detached'});
    assert.equal(await page.locator('.mu-notes .mu-card').count(), 1);
    assert.equal(await stackButton.locator('.mu-folder-name').innerText(), '设计组');
    await page.setViewportSize({width:390, height:460});
    await checkEdges(0, 1);
    await search.fill('Build notes');
    await checkEdges(0, 0);
    await search.press('Tab');
    assert.ok(await button('New folder').evaluate(el => el.matches(':focus-visible')));
    await search.fill('');
    await page.setViewportSize({width:1200, height:830});
    await page.emulateMedia({reducedMotion:'reduce'});
    await page.getByLabel('Import Markdown', {exact:true}).setInputFiles([
      {name:'Review.md', mimeType:'text/markdown', buffer:Buffer.from('# Other review\n\nSeparate document')},
      {name:'Links.md', mimeType:'text/markdown', buffer:Buffer.from('# Links\n\n[Design](Review.md)')},
    ]);
    const folder = button('设计组');
    await button('Review.md').dragTo(folder);
    await page.locator('.mu-notice').getByText(/already exists/).waitFor();
    await button('Dismiss message').tap();
    assert.match(await button('Review.md').locator('.mu-preview').innerText(), /Separate document/);
    assert.match(await folder.locator('.mu-preview').innerText(), /Check the layout/);
    await button('Links.md').dragTo(folder);
    await button('Cancel').tap();
    await button('Links.md').dragTo(folder);
    await button('Move').tap();
    await button('Links.md').waitFor({state:'hidden'});
    assert.equal(await button('设计组/Links.md').count(), 0);
    await folder.tap();
    await button('设计组/Links.md').waitFor();
    assert.equal(new URL(page.url()).hash, '#folder=' + encodeURIComponent('设计组'));
    await page.reload();
    await button('设计组/Links.md').waitFor();
    await page.keyboard.press('Control+Shift+n');
    assert.equal(await page.getByLabel('Relative path').count(), 0, 'No nested folder shortcut');
    await button('设计组/Links.md actions').tap();
    await item('Rename').tap();
    await page.getByLabel('Relative path').fill('设计组/v2/Links.md');
    await button('Save').tap();
    await page.locator('.mu-dialog-error').filter({hasText:'top-level folder'}).waitFor();
    await button('Cancel').tap();

    // A notebook saved by an older client may already contain deeper paths.
    await page.evaluate(() => new Promise((resolve, reject) => {
      const open = indexedDB.open('mu-web-notebook:' + new URL('.', location.href).pathname);
      open.onerror = () => reject(open.error);
      open.onsuccess = () => {
        const db = open.result, tx = db.transaction(['files','text'], 'readwrite');
        const Modified = new Date().toISOString(), path = '设计组/v2/Legacy.md';
        tx.objectStore('files').add({Path:'Archive', Dir:true, Size:0, Modified});
        tx.objectStore('files').add({Path:'设计组/v2', Dir:true, Size:0, Modified});
        tx.objectStore('files').add({Path:path, Dir:false, Size:3, Modified});
        tx.objectStore('text').add('old', path);
        tx.oncomplete = () => { db.close(); resolve(); };
        tx.onabort = () => { db.close(); reject(tx.error); };
      };
    }));
    await page.reload();
    await button('设计组/Links.md').dragTo(button('设计组/v2'));
    assert.equal(await button('Move').count(), 0);
    await search.fill('Legacy.md');
    await button('设计组/v2/Legacy.md').waitFor();
    await search.fill('');
    await button('设计组/v2').tap();
    await page.getByLabel('Import Markdown', {exact:true}).setInputFiles([
      {name:'Blocked.md', mimeType:'text/markdown', buffer:Buffer.from('No new deep notes')},
    ]);
    await page.locator('.mu-notice').getByText(/top-level folder/).waitFor();
    await button('Dismiss message').tap();
    await button('设计组/v2/Legacy.md').tap();
    await page.locator('.cm-content').press('End');
    await page.keyboard.insertText(' updated');
    await button('Back to library').tap();
    await button('设计组/v2/Legacy.md').getByText('old updated').waitFor();
    await page.locator('.mu-crumbs').getByRole('button', {name:'设计组', exact:true}).tap();
    await button('设计组/Links.md').dragTo(clear);
    await button('Move').tap();
    await button('设计组/Links.md').waitFor({state:'hidden'});
    await clear.tap();
    await button('Links.md').waitFor();

    await button('Archive').dragTo(button('设计组'));
    await button('Archive actions').tap();
    await item('Rename').waitFor();
    assert.equal(await item('Move to').count(), 0, 'A root folder cannot be moved into another folder');
    await item('Rename').tap();
    await page.getByLabel('Relative path').fill('设计组/Archive');
    await button('Save').tap();
    await page.locator('.mu-dialog-error').filter({hasText:'top-level folder'}).waitFor();
    await button('Cancel').tap();
    await button('Archive').waitFor();
    console.log('PASS single-level folder creation, move, import and legacy deep-note editing');

    // Open the note switcher with a wide writing margin, then in a compact
    // viewport where the menu has to scroll below the toolbar.
    await page.setViewportSize({width:1440, height:820});
    await sample.tap();
    const switcher = button('Switch notes');
    const picker = page.getByRole('menu', {name:'Switch notes'});
    await switcher.tap();
    await picker.waitFor();
    assert.equal(await button('Open in browser').count(), 0);
    assert.deepEqual(await page.locator('.mu-sheet').boundingBox(), {x:0, y:0, width:1440, height:820});
    const paperColumn = await page.locator('.mu-editor-parent .cm-content').boundingBox();
    const popover = await picker.boundingBox();
    assert.ok(popover.x + popover.width < paperColumn.x, 'Wide picker leaves the writing column clear');
    assert.equal(await item('Build notes').count(), 0, 'The current note is already in the toolbar');
    await item('Review · Library').waitFor();
    await item('Review · 设计组').waitFor();
    await page.keyboard.press('Escape');
    assert.ok(await switcher.evaluate(el => document.activeElement === el));
    await page.setViewportSize({width:350, height:306});
    await switcher.tap();
    const compact = await picker.boundingBox(), bar = await page.locator('.mu-note-nav').boundingBox();
    assert.ok(compact.y >= bar.y + bar.height && compact.y + compact.height <= 306 && compact.x >= 0 && compact.x + compact.width <= 350);
    await page.keyboard.press('End');
    assert.ok(await picker.locator('.mu-recent-list').evaluate(el => el.scrollTop > 0 && el.contains(document.activeElement)));
    await item('Review · 设计组').tap();
    await picker.waitFor({state:'hidden'});
    await page.locator('.mu-editor-parent .cm-content').getByText('Check the layout', {exact:false}).waitFor();
    assert.deepEqual(errors, []);
    console.log('PASS editor switcher placement, duplicate titles, keyboard navigation and compact scrolling');
    console.log('PASS folder navigation, drag, pin persistence, rename, move, collision and link warnings');
    console.log('PASS responsive cards, legacy session migration, light theme, Markdown previews, folder filter, search, sort, focus, scroll edges and reduced motion');
  } finally {
    await context.close();
  }
}

// Serve several releases at the same URL, with a second unsaved tab open.
async function checkWebUpdate(browser) {
  const index = await fs.readFile(path.join(output, 'index.html'), 'utf8');
  const worker = await fs.readFile(path.join(output, 'sw.js'), 'utf8');
  const legacy = `
    self.oninstall = e => e.waitUntil(caches.open('legacy').then(c => c.addAll(['./', './app.js', './app.css'])));
    self.onactivate = e => e.waitUntil(clients.claim());
    self.onfetch = e => e.respondWith(caches.match(e.request).then(r => r || fetch(e.request)));
  `;
  const files = new Map();
  const server = staticFiles(files);
  const digest = data => createHash('sha256').update(data).digest('base64');
  const script = digest(await fs.readFile(path.join(output, 'app.js')));
  const style = digest(await fs.readFile(path.join(output, 'app.css')));
  function publish(version) {
    const js = `window.build = ${version}; navigator.serviceWorker.register('./sw.js');`;
    const css = `:root { --build: ${version}; }`;
    files.set('app.js', js);
    files.set('app.css', css);
    files.set('sw.js', version ? worker : legacy);
    files.set('index.html', version ? index.replaceAll(script, digest(js)).replaceAll(style, digest(css))
      : '<textarea></textarea><link rel="stylesheet" href="./app.css"><script src="./app.js"></script>');
  }
  publish(0);
  const context = await browser.newContext();
  try {
    const url = 'http://127.0.0.1:' + await bind(server) + '/';
    const draft = await context.newPage();
    await draft.goto(url);
    await draft.waitForFunction(() => !!navigator.serviceWorker.controller);
    await draft.locator('textarea').fill('unsaved');
    const page = await context.newPage();
    await page.goto(url);
    const reload = async version => {
      await page.reload();
      assert.deepEqual(await page.evaluate(() => [window.build,
        Number(getComputedStyle(document.documentElement).getPropertyValue('--build'))]), [version, version]);
      assert.equal(await draft.locator('textarea').inputValue(), 'unsaved');
    };
    publish(1);
    await page.evaluate(async () => {
      navigator.serviceWorker.addEventListener('controllerchange', () => { window.upgraded = true; });
      await (await navigator.serviceWorker.ready).update();
    });
    await page.waitForFunction(() => window.upgraded);
    await reload(1);
    publish(2);
    await reload(2);
    publish(3);
    files.set('app.css', '/* stale */');
    await reload(2);
    await context.setOffline(true);
    await reload(2);
    await context.setOffline(false);
    publish(3);
    await reload(3);
    console.log('PASS legacy worker migration, one-refresh updates, unsaved sibling tab, mixed build rejection and offline fallback');
  } finally {
    await context.close();
    server.close();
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
    host = spawn(path.join(temp, 'mu-server'), ['-listen', '127.0.0.1:' + port, '-db', path.join(temp, 'test.db'), '-web-dir', output],
      {env, stdio: ['ignore', 'ignore', 'inherit']});
    const headers = {Authorization:'Bearer ' + token};
    await waitUntil(async () => {
      if (host.exitCode !== null) throw new Error('The test sync server exited early.');
      return fetch(server + '/v1/notes', {headers}).then(res => res.ok, () => false);
    }, 'the authenticated notebook');
    const webOrigin = 'http://127.0.0.1:' + await bind(web);
    browser = await chromium.launch({headless: true, executablePath: process.argv[2], args: ['--mute-audio']});
    await checkWebUpdate(browser);
    await checkEditingGeometry(browser, webOrigin);
    await checkTableComments(browser, webOrigin);
    await checkDocumentBlocks(browser, webOrigin);
    await checkTextSelection(browser, webOrigin);
    await checkHTMLComments(browser, webOrigin);
    await checkComments(browser, webOrigin);
    await checkLibrary(browser, webOrigin);
    await checkKeyboardSound(browser, webOrigin);
    const context = await browser.newContext();
    page = await context.newPage();
    const buttons = name => page.getByRole('button', {name, exact:true});
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    const openCloud = async (target = page) => {
      await target.getByRole('button', {name:'Settings', exact:true}).click();
      await target.getByRole('menuitem', {name:'Cloud sync', exact:true}).click();
    };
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
    // Exercise the actual Share button without touching the user's clipboard.
    await page.addInitScript(() => {
      window.copies = [];
      Object.defineProperty(navigator, 'clipboard', {value:{
        async write([item]) {
          window.startedOnClick = window.event?.type === 'click';
          const text = await (await item.getType('text/plain')).text();
          if (window.blockCopy) throw new DOMException('Document is not focused.', 'NotAllowedError');
          window.copies.push(text);
        },
        async writeText(text) {
          if (window.blockCopy) throw new DOMException('Document is not focused.', 'NotAllowedError');
          window.copies.push(text);
        },
      }});
    });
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
    const share = buttons('Share via Mu MCP');
    assert.deepEqual(await page.locator('.mu-note-nav button:visible').evaluateAll(items =>
      items.map(el => el.getAttribute('aria-label'))), ['Back to library', 'Switch notes', 'Share via Mu MCP', '事件流']);
    assert.equal(await share.evaluate(el => el.offsetWidth), await buttons('事件流').evaluate(el => el.offsetWidth));
    await share.click();
    await page.waitForFunction(() => window.copies.length === 1);
    assert.equal(await page.evaluate(() => window.startedOnClick), true);
    const copied = await page.evaluate(() => window.copies[0]);
    assert.equal(copied, server + '/app/#note=' + filename);
    const shared = await tool('read_note', {path:copied});
    assert.equal(shared.content, original);

    // Open the exact clipboard text in a browser connected to this notebook.
    const linked = await context.newPage();
    await linked.goto(server + '/app/');
    await openCloud(linked);
    const settings = linked.getByRole('dialog', {name:'Cloud sync'});
    await settings.getByLabel('Server URL').fill(server);
    await settings.getByLabel('Bearer token').fill(token);
    await settings.getByRole('button', {name:'Connect', exact:true}).click();
    await settings.getByRole('button', {name:'Sync now'}).waitFor();
    await settings.getByRole('button', {name:'Close'}).click();
    await linked.goto(copied);
    await linked.getByLabel('Note body').getByText('网页输入。').waitFor();
    await linked.close();
    await page.evaluate(() => { window.blockCopy = true; });
    await share.click();
    const manual = page.getByRole('dialog', {name:'Copy manually'});
    const text = manual.getByRole('textbox');
    await text.waitFor();
    assert.equal(await text.inputValue(), copied);
    assert.equal(await text.evaluate(el => el.selectionEnd - el.selectionStart), copied.length);
    assert.equal(await page.evaluate(() => window.copies.length), 1);
    assert.equal(await page.locator('.mu-share').textContent(), 'Share');
    assert.equal(await page.locator('.mu-notice:visible').count(), 0);
    await manual.getByRole('button', {name:'Close'}).click();
    await page.evaluate(() => { window.blockCopy = false; });
    console.log('PASS Share copies one link for browser and MCP, with manual copy on denial');
    await buttons('Back to library').click();
    await buttons(filename).waitFor();
    for (const selector of ['.mu-new-note', '.mu-card']) {
      await page.locator(selector).first().hover();
      await page.waitForFunction(sel => {
        const style = getComputedStyle(document.querySelector(sel));
        return style.transform !== 'none' && new DOMMatrix(style.transform).m42 < -2;
      }, selector);
      await page.emulateMedia({reducedMotion:'reduce'});
      await page.waitForFunction(sel => getComputedStyle(document.querySelector(sel)).transform === 'none', selector);
      await page.mouse.move(0, 0);
      await page.emulateMedia({reducedMotion:'no-preference'});
    }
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
    await share.click();
    await page.locator('.mu-notice:visible').waitFor();
    assert.equal(await page.evaluate(() => window.copies.length), 0);
    await buttons('Dismiss message').click();
    await buttons('Back to library').click();
    await page.locator('.mu-library-tools .mu-sync-warning').waitFor();
    await buttons('Settings').click();
    await page.getByRole('menuitem', {name:'Cloud sync', exact:true}).getByText('Check sync').waitFor();
    await page.keyboard.press('Escape');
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

    async function tool(name, args) {
      const res = await fetch(server + '/mcp', {method:'POST',
        headers:{...headers, 'Content-Type':'application/json', Accept:'application/json, text/event-stream'},
        body:JSON.stringify({jsonrpc:'2.0', id:1, method:'tools/call', params:{name, arguments:args}})});
      assert.equal(res.status, 200);
      const {result, error} = await res.json();
      assert.ok(!error && result && !result.isError, JSON.stringify(error ?? result?.content));
      return JSON.parse(result.content[0].text);
    }
    // Exercise a background pull without opening the sync dialog (which
    // deliberately moves focus and dismisses the comment form).
    {
      const path = 'Reading.md';
      let content = Array.from({length:100}, (_, i) => 'Reading paragraph ' + i).join('\n\n');
      let {revision} = await tool('write_note', {path, content});
      await pressSync();
      await buttons(path).click();
      const scroller = page.locator('.cm-scroller');
      await body.waitFor();
      await scroller.evaluate(el => { el.scrollTop = el.scrollHeight; });
      const line = body.getByText('Reading paragraph 95', {exact:true});
      await line.click();
      await page.keyboard.press('End');
      await page.keyboard.press('Shift+ArrowLeft');
      await page.keyboard.press('Shift+ArrowLeft');
      const original = await body.elementHandle();
      const top = (await line.boundingBox()).y;
      const pull = async (prefix, previous, marker) => {
        content = prefix + content.replace(previous, marker);
        ({revision} = await tool('write_note', {path, content, revision}));
        await page.evaluate(() => window.dispatchEvent(new Event('online')));
        await body.getByText(marker, {exact:true}).waitFor({timeout:40000});
        assert.ok(await original.evaluate(el => el.isConnected));
        assert.ok(Math.abs((await line.boundingBox()).y - top) <= 1);
      };
      await pull('Inserted above\n\n', 'Reading paragraph 96', 'Remote marker');
      assert.ok(await body.evaluate(el => el === document.activeElement));
      assert.equal(await page.evaluate(() => getSelection().toString()), '95');
      await page.locator('.mu-comment-trigger').click();
      const draft = page.getByLabel('写下评论');
      await draft.fill('Preserve this draft');
      await pull('Another insertion\n\n', 'Remote marker', 'Another marker');
      assert.ok(await draft.evaluate(el => el === document.activeElement));
      assert.equal(await draft.inputValue(), 'Preserve this draft');
      await draft.press('Control+Enter');
      await draft.waitFor({state:'hidden'});
      await buttons('Back to library').click();
      assert.equal((await tool('read_note', {path})).revision, revision);
      console.log('PASS live MCP changes preserve reading position, selection, focus and comment draft');
    }
    const pathOnServer = 'Release.md';
    const content = '# Release\n\n- [ ] Check the build';
    const created = await tool('write_note', {path:pathOnServer, content});
    await pressSync();
    await buttons(pathOnServer).locator('.mu-preview-check').waitFor();
    await buttons(pathOnServer).click();
    await body.getByText('Check the build', {exact:false}).waitFor();
    await buttons('Back to library').click();
    const saved = await tool('read_note', {path:pathOnServer});
    assert.equal(saved.revision, created.revision);
    assert.equal(saved.content, content);
    await syncNative();
    assert.equal(await fs.readFile(path.join(folder, pathOnServer), 'utf8'), content);
    assert.deepEqual(errors, []);
    console.log('PASS MCP write → Markdown preview and editor → native file');
    const revised = '# Release\n\n- [x] Check the build\n\n## Notes\n\n' + 'Long line '.repeat(80);
    await tool('write_note', {path:pathOnServer, revision:created.revision, content:revised, summary:'Verify the build'});
    await pressSync();
    await buttons(pathOnServer).click();
    await buttons('事件流').click();
    const entry = page.locator('.mu-timeline article button').filter({hasText:'Verify the build'});
    await entry.click();
    const review = page.getByLabel('改动审阅');
    assert.deepEqual(await review.locator('header span').allTextContents(), ['原文', '新版']);
    assert.equal(await review.getByText('Release', {exact:true}).count(), 2);
    assert.equal(await review.locator('.before').innerText(), 'Check the build');
    assert.ok(await review.locator('.before input').isDisabled());
    assert.ok(await review.locator('.after input').isChecked());
    assert.match(await review.locator('.after').innerText(), /Check the build/);
    for (const width of [1280, 375]) {
      await page.setViewportSize({width,height:780});
      assert.ok(await review.locator('.mu-change-scroll').evaluate(el => el.scrollWidth === el.clientWidth &&
        el.clientWidth > innerWidth * .95 && [...el.querySelectorAll('section')].every(row => {
          const [left,right] = [...row.children].map(cell => cell.getBoundingClientRect());
          return left.right === right.left && left.height === right.height && left.top === right.top;
        })));
    }
    await page.keyboard.press('Escape');
    await entry.click();
    await buttons('撤销此次改动').click();
    await review.waitFor({state:'detached'});
    await page.setViewportSize({width:1280,height:780});
    await buttons('Back to library').click();
    await pressSync();
    const restored = await tool('read_note', {path:pathOnServer});
    assert.equal(restored.content, content);
    assert.deepEqual(errors, []);
    console.log('PASS read-only MCP snapshots → full two-column review → undo and sync');
    const probe = webOrigin + '/blocked/';
    const requests = [];
    web.on('request', request => {
      if (request.url.startsWith('/blocked/')) requests.push(request.url);
    });
    const component = [
      content, '', '```mu-html height=120',
      '<style>body{background:url(https://blocked.invalid/bg)} span{color:#123456}</style>',
      '<article class="card"><span class="status badge success" onclick="alert(1)">Ready</span></article>',
      '<table><tr><td>Checks</td><td>42</td></tr></table>',
      '<script>document.body.remove()</script><img src="https://blocked.invalid/image">',
      '<meta http-equiv="refresh" content="0;url=https://blocked.invalid/">',
      '<a href="https://blocked.invalid/">Navigate</a><iframe></iframe>',
      '```', '', '```html', '<b>Example</b>', '```', '', 'After',
    ].join('\n').replaceAll('https://blocked.invalid/', probe);
    const diagramPath = 'Review diagrams.md';
    const diagram = label => ['```mu-html height=110 narrow=90',
      '<style>p{background:url(' + probe + 'bg)}</style><p>' + label + '</p>',
      '<script>alert(1)</script><img src="' + probe + 'img">', '```'].join('\n');
    const pixel = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==';
    const snapshot = newer => [content, '## Tasks', '**Check** [guide](https://example.invalid) and `run`',
      '1. First\n   - Child\n   - Other\n2. Second', '> One\n> Two', '---',
      '| Head | Detail | End |\n| --- | --- | --- |\n| key | | **value** |',
      diagram(newer ? 'New' : 'Old'), 'Shared',
      newer ? '' : diagram('Removed'), 'Middle', newer ? diagram('Added') : '',
      diagram('Same'), '![pixel](' + pixel + ')', '![bad](data:image/png;base64,invalid)',
      newer ? '' : '![remote](' + probe + 'remote)', '```html\n<b>Example</b>\n```',
      '```mu-html height=bad\n<style>hidden</style>\n```'].join('\n\n');
    const diagramOriginal = await tool('write_note', {path:diagramPath, content:snapshot(false)});
    await tool('write_note', {path:diagramPath, revision:diagramOriginal.revision, content:snapshot(true), summary:'Review diagrams'});
    await pressSync();
    await buttons(diagramPath).click();
    await buttons('事件流').click();
    await page.locator('.mu-timeline article button').filter({hasText:'Review diagrams'}).click();
    await page.setViewportSize({width:955,height:1000});
    assert.equal(await review.locator('h2').count(), 2);
    assert.equal(await review.locator('ol ul li').count(), 4);
    assert.equal(await review.locator('blockquote').count(), 2);
    assert.equal(await review.locator('hr').count(), 2);
    assert.equal(await review.locator('table td').count(), 12);
    assert.equal(await review.locator('tr:last-child td:last-child .mu-md-strong').count(), 2);
    assert.equal(await review.locator('.mu-md-link').first().innerText(), 'guide');
    assert.equal(await review.locator('.mu-md-inline-code').first().innerText(), 'run');
    assert.equal(await review.locator('a, [contenteditable=true], input:enabled').count(), 0);
    for (const [column, labels] of [['first', ['Old','Removed','Same']], ['last', ['New','Added','Same']]]) {
      const frames = review.locator('.mu-changes section > div:' + column + '-child iframe');
      assert.equal(await frames.count(), labels.length);
      for (const [index,label] of labels.entries()) {
        const el = frames.nth(index);
        await el.scrollIntoViewIfNeeded();
        await el.contentFrame().getByText(label, {exact:true}).waitFor();
        assert.ok(await el.evaluate(f => f.inert && f.getAttribute('sandbox') === '' && f.clientHeight === 90));
        assert.equal(await el.contentFrame().locator('script,img').count(), 0);
      }
    }
    await review.getByText('bad（图片不可用）', {exact:true}).first().waitFor();
    assert.equal(await review.locator('img[alt=pixel]').count(), 2);
    assert.ok(await review.locator('img[alt=pixel]').evaluateAll(list => list.every(im => im.naturalWidth === 1)));
    assert.equal(await review.locator('.mu-html-toggle').count(), 0);
    assert.match(await review.innerText(), /remote（图片不可用）/);
    assert.match(await review.innerText(), /<b>Example<\/b>/);
    assert.doesNotMatch(await review.innerText(), /mu-html|<style>|base64/);
    assert.deepEqual(requests, []);
    await page.keyboard.press('Escape');
    await buttons('Back to library').click();
    await page.setViewportSize({width:1280,height:780});
    console.log('PASS read-only diagram changes, shared previews, local images and blocked resources');
    await tool('write_note', {path:pathOnServer, revision:restored.revision, content:component});
    await pressSync();
    await buttons(pathOnServer).click();
    await body.getByText('After', {exact:true}).waitFor();
    const frame = body.locator('.mu-html-preview iframe');
    const status = frame.contentFrame().locator('.status');
    await status.waitFor();
    assert.equal(await frame.getAttribute('sandbox'), '');
    assert.equal(await frame.evaluate(el => el.clientHeight), 120);
    assert.equal(await status.evaluate(el => getComputedStyle(el).color), 'rgb(18, 52, 86)');
    assert.equal(await frame.contentFrame().locator('script, img, meta[content^="0"], a, iframe, [onclick]').count(), 0);
    assert.equal(await body.locator('.status').count(), 0);
    assert.equal(await status.evaluate(el => getComputedStyle(el).display), 'inline-flex');
    assert.equal(await frame.contentFrame().locator('.card').evaluate(el => getComputedStyle(el).borderTopWidth), '1px');
    assert.ok(await frame.contentFrame().locator('table').evaluate(el => el.offsetWidth === el.parentElement.clientWidth));
    assert.ok((await body.innerText()).includes('<b>Example</b>'));
    await buttons('Edit HTML').click();
    await frame.waitFor({state:'detached'});
    await buttons('Preview HTML').click();
    await status.waitFor();
    assert.ok(await buttons('Edit HTML').evaluate(el => el === document.activeElement));
    await page.keyboard.press('Enter');
    await buttons('Preview HTML').waitFor();
    await page.keyboard.press('Escape');
    await status.waitFor();
    await buttons('Edit HTML').click();
    await frame.waitFor({state:'detached'});
    await page.keyboard.insertText('<span>Local</span>');
    await body.getByText('After', {exact:true}).click();
    await frame.contentFrame().getByText('Local').waitFor();
    await buttons('Back to library').click();
    await pressSync();
    const edited = await tool('read_note', {path:pathOnServer});
    assert.equal(edited.content, component.replace('<style>', '<span>Local</span><style>'));
    const styled = edited.content.replace('#123456', '#aa3300');
    await tool('write_note', {path:pathOnServer, revision:edited.revision, content:styled});
    await pressSync();
    await buttons(pathOnServer).click();
    await status.waitFor();
    assert.equal(await status.evaluate(el => getComputedStyle(el).color), 'rgb(170, 51, 0)');
    assert.deepEqual(requests, []);
    assert.deepEqual(errors, []);
    const exported = await checkMarkdownExport(page, 1);
    assert.ok(exported.includes('```html\n<b>Example</b>\n```'));
    assert.ok(!exported.includes('mu-html') && exported.includes('After'));
    assert.deepEqual(requests, []);
    assert.equal((await tool('read_note', {path:pathOnServer})).content, styled);
    console.log('PASS isolated HTML, source editing, ordinary code and revisioned MCP restyling');

    // Exercise the exact Markdown distributed with the skill through MCP.
    await buttons('Back to library').click();
    const design = await fs.readFile(path.join(root, 'skills/mu-html/references/mail-delivery.md'), 'utf8');
    await tool('write_note', {path:'Delivery.md', content:design});
    await pressSync();
    await buttons('Delivery.md').click();
    // Keep all five examples mounted in CodeMirror's virtual viewport.
    for (const width of [1120, 390]) {
      await page.setViewportSize({width, height:3200});
      await frame.nth(4).contentFrame().getByText('聚合').waitFor();
      for (const item of await frame.all()) {
        assert.equal(await item.getAttribute('sandbox'), '');
        const fits = await item.contentFrame().locator('figure').evaluate(el =>
          el.getBoundingClientRect().bottom <= innerHeight && document.documentElement.scrollWidth <= innerWidth);
        assert.ok(fits, 'Diagram fits the frame at ' + width);
      }
      const sequence = frame.nth(1).contentFrame();
      const directions = await sequence.locator('.edge').evaluateAll(edges => edges.map(el => {
        const line = getComputedStyle(el, '::before');
        const marker = getComputedStyle(el, '::after');
        return [line.borderTopStyle, parseFloat(marker.left) > 0, marker.clipPath.startsWith('polygon(')];
      }));
      assert.deepEqual(directions, Array(3).fill([['solid',true,true], ['dashed',false,true]]).flat());
      const component = frame.nth(2);
      assert.equal(await component.evaluate(el => el.clientHeight), width === 390 ? 324 : 78);
      const connected = await component.contentFrame().locator('.stack').evaluate(el => {
        const [left, edge, right] = [...el.children].map(node => node.getBoundingClientRect());
        return innerWidth <= 480 ? left.bottom === edge.top && edge.bottom === right.top
          : left.right === edge.left && edge.right === right.left;
      });
      assert.ok(connected, 'The edge meets both component borders');
      const custom = frame.nth(3).contentFrame().locator('.changed');
      assert.equal(await custom.evaluate(el => getComputedStyle(el).borderTopColor), 'rgb(82, 113, 142)');
      const markers = await frame.nth(4).contentFrame().locator('.edge').evaluateAll(edges => edges.map(el =>
        [getComputedStyle(el, '::before').borderTopStyle,
          getComputedStyle(el, '::after').clipPath.includes('evenodd'),
          getComputedStyle(el, '::after').left === '0px']));
      assert.deepEqual(markers, [
        ['solid',false,false], ['dashed',false,false], ['solid',true,false],
        ['dashed',true,false], ['solid',true,true], ['solid',false,true],
      ]);
    }
    assert.deepEqual(errors, []);
    const portable = await checkMarkdownExport(page, 5);
    assert.ok(portable.includes('邮件投递设计') && !portable.includes('mu-html'));
    assert.equal((await tool('read_note', {path:'Delivery.md'})).content, design);
    console.log('PASS narrow-screen Markdown copy and portable ZIP with five decoded UML PNGs');
    console.log('PASS Mu UML skill via MCP, relation markers, custom styles and narrow layout');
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
