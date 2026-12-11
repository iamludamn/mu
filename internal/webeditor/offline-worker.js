// The build embeds the exact files and their combined content hash here.
const {version, assets} = MU_OFFLINE_BUILD;
const scope = self.registration.scope;
const prefix = 'mu-web:' + encodeURIComponent(scope) + ':';
const name = prefix + version;
const files = new Set(assets.map(path => new URL(path, scope).href));

self.addEventListener('install', event => {
  event.waitUntil(caches.open(name).then(cache =>
    cache.addAll([...files].map(url => new Request(url, {cache:'reload'})))));
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    for (const key of await caches.keys()) {
      if (key.startsWith(prefix) && key !== name) await caches.delete(key);
    }
    await self.clients.claim();
  })());
});

self.addEventListener('fetch', event => {
  const req = event.request;
  if (req.method !== 'GET' || req.headers.has('Authorization')) return;
  const url = new URL(req.url);
  url.hash = '';
  if (req.mode === 'navigate') {
    url.search = '';
    if (url.href === scope) url.pathname += 'index.html';
  }
  if (!files.has(url.href)) return;
  event.respondWith(caches.open(name).then(async cache => (await cache.match(url.href)) || fetch(req)));
});
