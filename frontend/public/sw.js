// Shows the notifications the server pushes to this browser (item-service
// internal/webpush.go; src/webPush.js subscribes), even with the page closed,
// and opens the app when one is clicked. Nothing else: pages aren't cached.

self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

self.addEventListener('push', (event) => {
  let message = {};
  try {
    message = event.data ? event.data.json() : {};
  } catch {
    message = { body: event.data ? event.data.text() : '' };
  }

  event.waitUntil(
    self.registration.showNotification(message.title || 'Em Iu Mua Gì', {
      body: message.body || '',
      icon: new URL('apple-touch-icon.png', self.registration.scope).href,
      // A nudge with the same tag ("time to buy" after "soon") takes the last one's place
      tag: message.tag || undefined,
      renotify: Boolean(message.tag),
      data: { url: self.registration.scope },
    }),
  );
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const url = event.notification.data?.url || self.registration.scope;
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((windows) => {
      const open = windows.find((w) => w.url.startsWith(self.registration.scope));
      return open ? open.focus() : self.clients.openWindow(url);
    }),
  );
});
