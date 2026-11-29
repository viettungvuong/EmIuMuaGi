// Notifications in the browser: the digest and nudges the phones get
// (item-service internal/notify.go, nudge.go), sent through the browser's own
// push service, so they come even with the page closed. public/sw.js shows
// them. On while this browser has a push subscription; the server keeps its
// language and, from the IP, its time zone, refreshed on every page load.
import client from './api/client';
import { getLanguage } from './i18n';

const SW_URL = `${import.meta.env.BASE_URL}sw.js`;

// Push needs a service worker and a secure page (https, or localhost)
export const webPushSupported = () =>
  typeof window !== 'undefined' &&
  window.isSecureContext &&
  'serviceWorker' in navigator &&
  'PushManager' in window &&
  'Notification' in window;

// "granted", "denied" (blocked in the browser's settings) or "default" (not asked yet)
export const webPushPermission = () => (webPushSupported() ? Notification.permission : 'denied');

async function registration() {
  await navigator.serviceWorker.register(SW_URL);
  return navigator.serviceWorker.ready;
}

// The server's public key, as PushManager.subscribe wants it
async function serverKey() {
  const { data } = await client.get('/api/notifications/web/key');
  const base64 = data.public_key.replace(/-/g, '+').replace(/_/g, '/');
  const raw = atob(base64 + '='.repeat((4 - (base64.length % 4)) % 4));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

const sameKey = (a, b) => {
  if (!a || !b) return false;
  const x = new Uint8Array(a);
  return x.length === b.length && x.every((byte, i) => byte === b[i]);
};

// This browser's subscription, made with the server's current key; `create`
// subscribes when there's none. One made with an older key is replaced.
async function subscription(create) {
  const reg = await registration();
  let sub = await reg.pushManager.getSubscription();
  if (!sub && !create) return null;

  const key = await serverKey();
  if (sub && !sameKey(sub.options?.applicationServerKey, key)) {
    await sub.unsubscribe();
    sub = null;
  }
  return sub || reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key });
}

const save = (sub) => client.put('/api/notifications/web', { subscription: sub.toJSON(), language: getLanguage() });

// Whether notifications reach this browser now
export async function webPushEnabled() {
  if (webPushPermission() !== 'granted') return false;
  const reg = await navigator.serviceWorker.getRegistration(SW_URL);
  return Boolean(await reg?.pushManager.getSubscription());
}

// Settings' switch, on: asks the browser, then tells the server where to send.
// Resolves false when the person said no.
export async function enableWebPush() {
  if (!webPushSupported()) return false;
  if ((await Notification.requestPermission()) !== 'granted') return false;
  await save(await subscription(true));
  return true;
}

// Settings' switch, off
export async function disableWebPush() {
  if (!webPushSupported()) return;
  const reg = await navigator.serviceWorker.getRegistration(SW_URL);
  const sub = await reg?.pushManager.getSubscription();
  if (!sub) return;
  await client.delete('/api/notifications/web', { data: { endpoint: sub.endpoint } });
  await sub.unsubscribe();
}

// On every page load while logged in and on changing language, while
// notifications are on: the server learns who is logged in here now, in what
// language, and where (the time zone of the IP)
export async function refreshWebPush() {
  if (webPushPermission() !== 'granted') return;
  try {
    const sub = await subscription(false);
    if (sub) await save(sub);
  } catch (err) {
    console.warn('Could not refresh browser notifications:', err);
  }
}

// On logging out, while the session still works: the next person here
// shouldn't get them. The browser keeps its subscription for whoever logs in
// next, as a phone keeps its permission.
export async function forgetWebPush() {
  if (webPushPermission() !== 'granted') return;
  try {
    const reg = await navigator.serviceWorker.getRegistration(SW_URL);
    const sub = await reg?.pushManager.getSubscription();
    if (sub) await client.delete('/api/notifications/web', { data: { endpoint: sub.endpoint } });
  } catch (err) {
    console.warn('Could not stop browser notifications:', err);
  }
}
