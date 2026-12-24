import { api } from '../api';

/** Why this browser cannot receive notifications, or empty when it can. */
export function pushProblem(): string {
  if (!window.isSecureContext) return 'Browsers only allow notifications over HTTPS or on localhost.';
  if (!('serviceWorker' in navigator) || !('PushManager' in window)) return 'This browser does not support notifications. On iPhone and iPad, add Chaski to the Home Screen first.';
  if (Notification.permission === 'denied') return 'Notifications are blocked for this site in the browser settings.';
  return '';
}

async function current(): Promise<PushSubscription | null> {
  const reg = await navigator.serviceWorker.getRegistration();
  return (await reg?.pushManager.getSubscription()) ?? null;
}

export const pushEnabled = async () => !pushProblem() && Boolean(await current());

function decodeKey(text: string): Uint8Array<ArrayBuffer> {
  const raw = atob(text.replace(/-/g, '+').replace(/_/g, '/'));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

export async function enablePush() {
  if ((await Notification.requestPermission()) !== 'granted') throw new Error('Notifications were not allowed.');
  const reg = await navigator.serviceWorker.ready;
  const { key } = await api.pushKey();
  const { endpoint, keys } = (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: decodeKey(key) })).toJSON();
  await api.pushSubscribe({ endpoint: endpoint!, p256dh: keys!.p256dh, auth: keys!.auth });
}

export async function disablePush() {
  const sub = await current();
  if (!sub) return;
  await api.pushUnsubscribe(sub.endpoint);
  await sub.unsubscribe();
}
