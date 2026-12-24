self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()));

const pages = () => self.clients.matchAll({ type: 'window', includeUncontrolled: true });

// Browsers revoke a subscription that receives messages without showing them, so only a visible page is an excuse.
self.addEventListener('push', (e) => {
  const n = e.data?.json() ?? {};
  e.waitUntil((async () => {
    const looking = (await pages()).some((c) => c.visibilityState === 'visible' && c.focused);
    if (looking && n.tag !== 'test') return;
    await self.registration.showNotification(n.title || 'Chaski', {
      body: n.body, tag: n.tag, renotify: Boolean(n.tag), requireInteraction: Boolean(n.urgent), icon: '/icon.svg', data: { url: n.url || '/' },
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
