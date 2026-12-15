// Only navigation selects a new build. Open editors keep their current code.
const scope = self.registration.scope;
const prefix = 'mu-web:' + encodeURIComponent(scope) + ':';
const name = prefix + 'assets';
const entry = new URL('index.html', scope).href;
const pinned = /^\.\/(?:app\.js|app\.css|icon\.svg|fonts\/[\w.-]+\.(?:otf|woff2))\?sha256=([A-Za-z0-9+/]{43}=)$/;

function asset(path) {
  const match = pinned.exec(path);
  if (!match) throw Error('Invalid Mu asset');
  return new Request(new URL(path, scope), {cache:'reload', integrity:'sha256-' + match[1]});
}

async function update() {
  const cache = await caches.open(name);
  const previous = await cache.match(entry);
  try {
    const page = await fetch(entry, {cache:'no-store', signal:AbortSignal.timeout(5000)});
    if (!page.ok || page.redirected) throw Error('Unavailable Mu entry page');
    const html = await page.clone().text();
    const manifest = html.match(/<!-- mu-assets (.+) -->/);
    if (!manifest) throw Error('Missing Mu asset list');
    const files = JSON.parse(manifest[1]).map(asset);
    const stored = new Set((await cache.keys()).map(r => r.url));
    const missing = files.filter(file => !stored.has(file.url));
    // addAll checks every digest and commits the batch atomically. A failed
    // or interrupted deployment must never replace the last offline entry.
    if (missing.length) await cache.addAll(missing);
    await cache.put(entry, page.clone());
    // A sibling tab may still request a font from an older stylesheet.
    stored.delete(entry);
    for (const file of files) stored.delete(file.url);
    if (stored.size && !(await self.clients.matchAll()).length) {
      await Promise.all([...stored].map(url => cache.delete(url)));
    }
    return page;
  } catch (error) {
    if (previous) return previous;
    throw error;
  }
}

let pending;
function refresh() {
  return pending ??= update().finally(() => { pending = null; });
}

self.addEventListener('install', event => {
  event.waitUntil(refresh().then(() => self.skipWaiting()));
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    await self.clients.claim();
    for (const key of await caches.keys()) {
      if (key.startsWith(prefix) && key !== name) await caches.delete(key);
    }
  })());
});

self.addEventListener('fetch', event => {
  const req = event.request;
  if (req.method !== 'GET' || req.headers.has('Authorization') || !req.url.startsWith(scope)) return;
  const url = new URL(req.url);
  if (req.mode === 'navigate') {
    url.search = url.hash = '';
    if (url.href === scope || url.href === entry) event.respondWith(refresh().then(page => page.clone()));
    return;
  }
  const path = './' + req.url.slice(scope.length);
  if (!pinned.test(path)) return;
  event.respondWith(caches.open(name).then(async cache => (await cache.match(req)) || fetch(asset(path))));
});
