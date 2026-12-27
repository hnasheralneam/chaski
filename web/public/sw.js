// Bump the version suffix (e.g. chaski-shell-v2) whenever SHELL changes or cached /assets/ should be purged;
// the activate handler deletes all caches whose name does not match CACHE.
const CACHE = 'chaski-shell-v1';
const SHELL = [
  '/',
  '/manifest.webmanifest',
  '/icon.svg',
  '/icon-192.png',
  '/icon-512.png',
  '/icon-maskable-192.png',
  '/icon-maskable-512.png',
  '/apple-touch-icon.png',
];

self.addEventListener('install', (e) => {
  e.waitUntil(
    caches.open(CACHE).then((c) => c.addAll(SHELL).catch(() => {})).then(() => self.skipWaiting()),
  );
});

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener('fetch', (e) => {
  const req = e.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith('/api/')) return;

  // Network-first for navigations so fresh builds load immediately, with offline shell fallback.
  if (req.mode === 'navigate') {
    e.respondWith(
      fetch(req)
        .then((res) => {
          if (res.ok) {
            const copy = res.clone();
            caches.open(CACHE).then((c) => c.put('/', copy)).catch(() => {});
          }
          return res;
        })
        .catch(() => caches.match('/').then((r) => r || Response.error())),
    );
    return;
  }

  // Stale-while-revalidate for hashed assets and icons.
  if (url.pathname.startsWith('/assets/') || SHELL.includes(url.pathname)) {
    e.respondWith(
      caches.match(req).then((cached) => {
        const fetched = fetch(req)
          .then((res) => {
            if (res.ok) {
              const copy = res.clone();
              caches.open(CACHE).then((c) => c.put(req, copy)).catch(() => {});
            }
            return res;
          })
          .catch(() => cached);
        return cached || fetched;
      }),
    );
  }
});

const pages = () => self.clients.matchAll({ type: 'window', includeUncontrolled: true });

// Browsers revoke a subscription that receives messages without showing them, so only a visible page is an excuse.
self.addEventListener('push', (e) => {
  const n = e.data?.json() ?? {};
  e.waitUntil((async () => {
    const looking = (await pages()).some((c) => c.visibilityState === 'visible' && c.focused);
    if (looking && n.tag !== 'test') return;
    await self.registration.showNotification(n.title || 'Chaski', {
      body: n.body, tag: n.tag, renotify: Boolean(n.tag), requireInteraction: Boolean(n.urgent), icon: '/icon-192.png', badge: '/icon-maskable-192.png', data: { url: n.url || '/' },
    });
  })());
});

self.addEventListener('notificationclick', (e) => {
  e.notification.close();
  e.waitUntil((async () => {
    const [page] = await pages();
    if (!page) return self.clients.openWindow(e.notification.data.url);
    await page.focus();
    page.postMessage({ open: e.notification.data.url });
  })());
});
