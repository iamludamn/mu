'use strict';

// python3 scripts/build-web.py --standalone
// NODE_PATH=/path/to/playwright-core/parent node scripts/bench-web/outline.cjs /path/to/chromium
const assert = require('node:assert/strict');
const path = require('node:path');
const {chromium} = require('playwright-core');

function installProbe() {
  const body = document.querySelector('.cm-scroller');
  const list = document.querySelector('.mu-outline-list');
  const rail = document.querySelector('.mu-outline-toggle');
  const rows = [...list.querySelectorAll('button')];
  const ticks = [...rail.children];
  const frames = [];
  function sample(t) {
    const current = list.querySelector('[aria-current]');
    const active = rows.indexOf(current);
    const tick = rail.querySelector('.active');
    const outer = list.getBoundingClientRect(), box = current?.getBoundingClientRect();
    const y = body.getBoundingClientRect().top;
    const heading = [...body.querySelectorAll('.mu-md-h1, .mu-md-h2')].reverse().find(el => el.getBoundingClientRect().top <= y + 12);
    frames.push({ms:Math.round(t), y:body.scrollTop, active, top:heading ? Number(heading.textContent.match(/\d+/)?.[0] ?? 0) : null,
      tick:ticks.indexOf(tick), list:list.scrollTop, visible:!!box && box.top >= outer.top - 1 && box.bottom <= outer.bottom + 1,
      rowFade:!!current?.getAnimations().some(a=>a.transitionProperty?.endsWith('color')),
      tickFade:!!tick?.getAnimations().some(a=>a.transitionProperty?.endsWith('color'))});
    requestAnimationFrame(sample);
  }
  window.samples = frames;
  requestAnimationFrame(sample);
}

async function run() {
  const browser = await chromium.launch({executablePath:process.argv[2], headless:true});
  try {
    const page = await browser.newPage({viewport:{width:1080,height:640}, serviceWorkers:'block'});
    await page.route('**/*', route => {
      const url = new URL(route.request().url());
      if (url.host !== 'mu.test') return route.abort();
      return route.fulfill({path:path.resolve(__dirname, '../../dist/web', url.pathname.slice(1) || 'index.html')});
    });
    await page.goto('https://mu.test/');
    const note = '# Outline\n\n' + Array.from({length:160}, (_,i) =>
      '## Section ' + (i+1) + '\n\nParagraph one.\n\nParagraph two.\n\n').join('');
    await page.getByLabel('Import Markdown', {exact:true}).setInputFiles({name:'Outline.md', mimeType:'text/markdown', buffer:Buffer.from(note)});
    const rail = page.locator('.mu-outline-toggle'), list = page.locator('.mu-outline-list');
    await rail.click();
    await list.locator('button').nth(160).waitFor();
    await page.evaluate(() => document.fonts.ready.then(() => true));
    await page.waitForTimeout(380);
    await page.evaluate(installProbe);
    const frames = async label => {
      await page.waitForTimeout(260);
      const rows = await page.evaluate(() => samples.splice(0));
      const moving = rows.filter((row,i) => i && row.y !== rows[i-1].y);
      const last = rows.at(-1);
      const tail = rows.filter(r => r.ms > moving.at(-1)?.ms);
      console.log(label, JSON.stringify({moves:moving.length, topDifference:moving.filter(r=>r.top!==null && r.active!==r.top).length,
        clipped:moving.filter(r=>!r.visible).length, fade:rows.filter(r=>r.rowFade || r.tickFade).length,
        tail:tail.filter(r=>r.rowFade || r.tickFade || r.list!==moving.at(-1).list).length, last}));
      if (process.env.MU_TRACE) require('node:fs').writeFileSync(path.join(process.env.MU_TRACE,label+'.json'),JSON.stringify(rows));
      return {rows,moving,last,tail};
    };
    const wheel = async (n,dy) => {
      await page.mouse.move(650,340);
      for (let i=0;i<n;i++) await page.mouse.wheel(0,dy);
    };
    await wheel(36,170);
    const forward = await frames('forward');
    await wheel(10,1310);
    const fast = await frames('fast');
    if (process.env.MU_TRACE) await page.screenshot({path:path.join(process.env.MU_TRACE,'fast.png')});
    await wheel(24,-545);
    const reverse = await frames('reverse');
    await page.mouse.move(90,300);
    await page.mouse.wheel(0,1200);
    const manual = await frames('manual');
    await list.locator('button').nth(71).click();
    const jump = await frames('jump');
    await rail.click();
    await page.waitForTimeout(300);
    await wheel(19,-660);
    const collapsed = await frames('collapsed');
    await page.evaluate(async () => {await window.muAdjustZoom(1);await window.muAdjustZoom(1)});
    await page.waitForTimeout(300);
    await wheel(30,300);
    const zoom = await frames('zoom');
    await rail.click();
    await page.waitForTimeout(300);
    await wheel(26,320);
    const zoomOpen = await frames('zoomOpen');
    await list.locator('button').nth(160).click();
    const end = await frames('end');
    await list.locator('button').nth(159).click();
    const nearEnd = await frames('nearEnd');
    for (const {moving,last} of [forward,fast,reverse,zoomOpen]) {
      assert.ok(moving.length >= 3 && moving.every(r => r.visible) && last.visible);
    }
    assert.equal(jump.last.active,71);
    assert.equal(end.last.active,160);
    assert.equal(nearEnd.last.active,159);
    assert.notEqual(manual.last.list,reverse.last.list);
    assert.equal(manual.last.y,reverse.last.y);
    for (const {rows,last,tail,moving} of [forward,fast,reverse,jump,collapsed,zoom,zoomOpen]) {
      assert.ok(tail.every(r => r.list === moving.at(-1).list));
      assert.ok(moving.every(r => r.top === null || r.active === r.top));
      assert.ok(rows.every(r=>!r.rowFade && !r.tickFade));
      assert.ok(rows.every(r => r.tick === Math.floor(r.active * 8 / 161)));
      assert.equal(last.active,last.top);
    }
  } finally { await browser.close(); }
}
run().catch(e=>{console.error(e);process.exitCode=1});
