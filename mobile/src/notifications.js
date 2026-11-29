// Notifications at 0:00, 9:00 and 17:00: the dates coming up, what's due today,
// what the partner added, and what's still not bought 3 days / a week on. Plus
// nudges at an item's own times: an hour before its deadline, and 5 minutes
// before and at its time to buy.
//
// The server sends them (item-service internal/notify.go) to this phone's Expo
// push token, which needs the EAS project id and, on Android, Firebase (see
// app.config.js). Until push works on this phone, the phone schedules the same
// digest and nudges itself from what it last loaded, all but news of new items,
// which only the server knows in time. Never both, so nothing arrives twice.
import Constants from 'expo-constants';
import * as Notifications from 'expo-notifications';
import { Platform } from 'react-native';
import client from './api/client';
import { t } from './i18n';
import { showDate, zonedDate, zonedParts } from './timezone';

const CHANNEL_ID = 'digest'; // the server sends to this one too (internal/push.go)
const OLD_CHANNEL_ID = 'dates'; // the morning date reminders of 1.0.2

// The phone's digest, as the server's
const DIGEST_HOURS = [0, 9, 17];
const DAY_MS = 24 * 60 * 60 * 1000;
const REMIND_AFTER_DAYS = [3, 7];
const DEADLINE_NUDGE_MS = 60 * 60 * 1000;
const BUY_NUDGE_MS = 5 * 60 * 1000;
const MAX_SCHEDULED = 60; // iOS keeps at most 64 pending notifications per app
const MAX_LISTED = 3; // names on a line before the rest become "+N"

// Shown even while the app is open
Notifications.setNotificationHandler({
  handleNotification: async () => ({
    shouldShowBanner: true,
    shouldShowList: true,
    shouldPlaySound: true,
    shouldSetBadge: false,
  }),
});

// Asks only the first time; Android 13+ needs the channel to exist before it can ask
async function allowed() {
  if (Platform.OS === 'android') {
    await Notifications.setNotificationChannelAsync(CHANNEL_ID, {
      name: t('notifications.channel'),
      importance: Notifications.AndroidImportance.HIGH,
    });
    await Notifications.deleteNotificationChannelAsync(OLD_CHANNEL_ID);
  }
  const current = await Notifications.getPermissionsAsync();
  if (current.granted || !current.canAskAgain) return current.granted;
  return (await Notifications.requestPermissionsAsync()).granted;
}

const projectId = Constants.expoConfig?.extra?.eas?.projectId ?? Constants.easConfig?.projectId;

let registered = null; // the token the server has, to take back on logging out

async function register(language) {
  if (!(await allowed())) return;
  if (!projectId) {
    console.warn('No EAS project id (EXPO_PUBLIC_EAS_PROJECT_ID): the phone schedules its own notifications');
    return;
  }
  try {
    const { data: token } = await Notifications.getExpoPushTokenAsync({ projectId });
    await client.put('/api/notifications/token', { token, language });
    registered = token;
    // The server sends everything now: drop what the phone had scheduled
    await Notifications.cancelAllScheduledNotificationsAsync();
  } catch (err) {
    console.warn('No push notifications, the phone schedules its own:', err?.message ?? err);
  }
}

async function unregister() {
  const token = registered;
  registered = null;
  await Notifications.cancelAllScheduledNotificationsAsync();
  if (token) await client.delete('/api/notifications/token', { data: { token } });
}

// Digest times, days and the times in its text are on the clock of the zone
// the IP is in (timezone.js), not the phone's

// The first digest time at or after t / at or before t
function slotFrom(t) {
  const p = zonedParts(t);
  for (let day = 0; day <= 1; day++) {
    for (const h of DIGEST_HOURS) {
      const slot = zonedDate(p.year, p.month, p.day + day, h);
      if (slot >= t) return slot;
    }
  }
}
function slotUntil(t) {
  const p = zonedParts(t);
  for (let day = 0; day <= 1; day++) {
    for (const h of [...DIGEST_HOURS].reverse()) {
      const slot = zonedDate(p.year, p.month, p.day - day, h);
      if (slot <= t) return slot;
    }
  }
}

// Midnight starting the day of `d`, `days` on
const dayStart = (d, days = 0) => {
  const p = zonedParts(d);
  return zonedDate(p.year, p.month, p.day + days);
};
const sameDay = (a, b) => dayStart(a).getTime() === dayStart(b).getTime();
const timeOf = (d) => showDate(d, { hour: '2-digit', minute: '2-digit' });

function dayOf(date, slot) {
  if (sameDay(date, slot)) return t('notifications.today');
  if (sameDay(date, dayStart(slot, 1))) return t('notifications.tomorrow');
  return showDate(date, { day: '2-digit', month: '2-digit' });
}

const listNames = (names) =>
  names.length <= MAX_LISTED ? names.join(', ') : `${names.slice(0, MAX_LISTED).join(', ')} +${names.length - MAX_LISTED}`;

function render(slot, { dates, due, reminders }) {
  const lines = [];
  const titles = [];
  if (dates.length) {
    titles.push(t('notifications.datesTitle'));
    dates.slice(0, MAX_LISTED).forEach((d) => lines.push(`📅 ${dayOf(d.at, slot)} ${timeOf(d.at)} · ${d.name}`));
    if (dates.length > MAX_LISTED) lines.push(`📅 +${dates.length - MAX_LISTED}`);
  }
  if (due.length) {
    titles.push(t('notifications.dueTitle'));
    lines.push(t('notifications.due', { items: listNames(due.map((d) => `${d.name} (${timeOf(d.at)})`)) }));
  }
  if (reminders.length) {
    titles.push(t('notifications.remindTitle'));
    const names = reminders.map((r) => `${r.name} (${t(r.week ? 'notifications.week' : 'notifications.days')})`);
    lines.push(t('notifications.notBought', { items: listNames(names) }));
  }
  const title = titles.length === 1 ? titles[0] : t('notifications.mixedTitle');
  return { title, body: lines.join('\n') };
}

// A nudge at an item's own time: `kind` is deadlineSoon, buySoon or buyNow
const nudge = (kind, name, at) => ({
  title: t(`notifications.${kind}Title`),
  body: t(`notifications.${kind}`, { name, time: timeOf(at) }),
});

// The notifications to come, from the couple's dates and the items not bought
// yet: [{ at, content }], soonest first
function plan({ me, partner, schedules, items }) {
  const now = new Date();
  const slots = new Map(); // digest time → { dates, due, reminders }
  const nudges = [];
  const at = (slot) => {
    const key = slot.getTime();
    if (!slots.has(key)) slots.set(key, { dates: [], due: [], reminders: [] });
    return slots.get(key);
  };

  // Each date comes up in the two digests before it
  for (const s of schedules) {
    const date = new Date(s.scheduled_at);
    if (date <= now) continue;
    const last = slotUntil(date);
    for (const slot of [slotUntil(new Date(last - 1)), last]) {
      if (slot > now) at(slot).dates.push({ at: date, name: s.restaurant_name });
    }
  }

  // For whoever is to buy it: the owner's partner, or the owner on their own
  for (const item of items) {
    const toBuy = partner ? item.owner === partner : item.owner === me;
    if (!toBuy || item.bought) continue;
    for (const days of REMIND_AFTER_DAYS) {
      const slot = slotFrom(new Date(new Date(item.created_at).getTime() + days * DAY_MS));
      if (slot > now) at(slot).reminders.push({ name: item.item_name, week: days === 7 });
    }

    // Due today, in the day's first digest; and an hour before
    if (item.deadline_at) {
      const deadline = new Date(item.deadline_at);
      const first = slotFrom(dayStart(deadline));
      if (first > now && first <= deadline) at(first).due.push({ name: item.item_name, at: deadline });
      const soon = new Date(deadline - DEADLINE_NUDGE_MS);
      if (soon > now) nudges.push({ at: soon, content: nudge('deadlineSoon', item.item_name, deadline) });
    }
    // 5 minutes before the time to buy, and at it
    if (item.buy_at) {
      const buy = new Date(item.buy_at);
      const soon = new Date(buy - BUY_NUDGE_MS);
      if (soon > now) nudges.push({ at: soon, content: nudge('buySoon', item.item_name, buy) });
      if (buy > now) nudges.push({ at: buy, content: nudge('buyNow', item.item_name, buy) });
    }
  }

  const digests = [...slots.entries()].map(([time, news]) => {
    const slot = new Date(time);
    return { at: slot, content: render(slot, news) };
  });
  return [...digests, ...nudges].sort((a, b) => a.at - b.at).slice(0, MAX_SCHEDULED);
}

async function scheduleOwn({ me, partner, schedules }) {
  if (registered) return; // the server sends them
  const { data: items } = await client.get('/api/items', { params: { hide_bought: true } });
  const planned = plan({ me, partner, schedules, items });

  await Notifications.cancelAllScheduledNotificationsAsync();
  if (!planned.length || !(await allowed())) return;
  for (const { at, content } of planned) {
    await Notifications.scheduleNotificationAsync({
      content,
      trigger: { type: Notifications.SchedulableTriggerInputTypes.DATE, date: at, channelId: CHANNEL_ID },
    });
  }
}

// One at a time, so a logout can't overtake the registration it undoes, and
// the phone's own digest knows whether push works
let queue = Promise.resolve();
const enqueue = (task, what) => {
  queue = queue.then(task).catch((err) => console.error(`Failed to ${what}:`, err));
  return queue;
};

// On every launch while logged in, on logging in and on changing language
export function registerForPush(language) {
  if (Platform.OS === 'web') return Promise.resolve(); // a browser gets none
  return enqueue(() => register(language), 'register for push notifications');
}

// Whenever the list screen has loaded the dates and who the partner is.
// `user` is /api/me, `schedules` is /api/schedules.
export function syncPhoneDigest(user, schedules) {
  if (Platform.OS === 'web' || !user) return Promise.resolve();
  const args = { me: user.id, partner: user.partner_id ?? null, schedules };
  return enqueue(() => scheduleOwn(args), 'schedule notifications');
}

// On logging out, while the session still works: the next person on this phone
// shouldn't get them
export function unregisterPush() {
  if (Platform.OS === 'web') return Promise.resolve();
  return enqueue(unregister, 'stop notifications');
}
