'use strict';

// Read-only layout check using Mu's built standalone app. No listener, real
// notebook, cloud connection, external requests or persistent browser profile.
const fs = require('node:fs/promises');
const path = require('node:path');
const {chromium} = require('playwright-core');

async function measure(page, content, name) {
  const editor = page.getByLabel('Note body');
  await page.getByRole('button', {name:'New note', exact:true}).click();
  await page.waitForFunction(() => document.activeElement?.matches('.cm-content'));
  await page.keyboard.insertText('Layout check\n\n' + content + '\n');
  await editor.blur();
  const frames = editor.locator('.mu-html-preview iframe');
  const count = (content.match(/^ {0,3}(?:`{3,}|~{3,})mu-html\b/gm) || []).length;
  if (!count) throw Error(name + ': no mu-html fences');
  await page.evaluate(() => document.fonts.ready.then(() => true));
  if (await frames.count() !== count) {
    throw Error(name + ': check fence syntax or measure a shorter excerpt so all frames mount');
  }
  const measurements = [];
  for (const width of [1120, 390]) {
    await page.setViewportSize({width, height:4000});
    await page.evaluate(() => new Promise(resolve =>
      requestAnimationFrame(() => requestAnimationFrame(() => resolve()))));
    const sizes = [];
    for (let i = 0; i < count; i++) {
      const frame = frames.nth(i);
      await frame.contentFrame().locator('body > *').first().waitFor({state:'attached'});
      sizes.push(await frame.contentFrame().locator('body').evaluate(body => {
        const height = Math.ceil(Math.max(body.getBoundingClientRect().bottom,
          ...Array.from(body.children, el => el.getBoundingClientRect().bottom)));
        return {width:innerWidth, frame:innerHeight, height,
          horizontal:document.documentElement.scrollWidth > innerWidth};
      }));
    }
    measurements.push(sizes);
  }
  return measurements[0].map((desktop, i) => {
    const narrow = measurements[1][i];
    const fit = value => Math.max(64, value.height + 4);
    const suggestion = Math.max(fit(desktop), fit(narrow)) > 800 ? 'Split this block'
      : 'height=' + fit(desktop) + (fit(narrow) === fit(desktop) ? '' : ' narrow=' + fit(narrow));
    return {block:i + 1, desktop, narrow, suggestion};
  });
}

async function main([exe, site, ...files]) {
  if (!files.length) throw Error('Usage: node measure.cjs CHROMIUM DIST_WEB NOTE.md [...]');
  await fs.access(path.join(site, 'index.html'));
  const browser = await chromium.launch({headless:true, executablePath:exe});
  try {
    for (const file of files) {
      const page = await browser.newPage({serviceWorkers:'block', viewport:{width:1120, height:4000}});
      page.setDefaultTimeout(5000);
      try {
        await page.route('**/*', route => {
          const url = new URL(route.request().url());
          if (url.origin !== 'http://127.0.0.1' ||
              !/^\/(?:index\.html|app\.(?:js|css)|icon\.svg|fonts\/[\w.-]+\.otf)$/.test(url.pathname)) {
            return route.abort();
          }
          return route.fulfill({path:path.join(site, url.pathname)});
        });
        await page.goto('http://127.0.0.1/index.html');
        const blocks = await measure(page, await fs.readFile(file, 'utf8'), file);
        console.log(JSON.stringify({file, blocks}));
      } finally { await page.close(); }
    }
  } finally { await browser.close(); }
}

main(process.argv.slice(2)).catch(error => { console.error(error.message); process.exitCode = 1; });
