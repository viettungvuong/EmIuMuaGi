// The time zone the app shows and picks times in: the one the server places
// this connection's IP in (item-service internal/timezone.go), whatever this
// computer's own clock is set to. Times travel and are stored as UTC; only
// showing them, and turning a picked day and time into one, uses the zone.
// Until the server answers (or when it can't), the zone it gave last time,
// else the browser's.
import { useSyncExternalStore } from 'react';
import client from './api/client';
import { dateLocale } from './i18n';

const STORAGE_KEY = 'timeZone';

function isZone(name) {
  if (typeof name !== 'string' || !name) return false;
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: name });
    return true;
  } catch {
    return false;
  }
}

export function browserTimeZone() {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  } catch {
    return 'UTC';
  }
}

function savedZone() {
  try {
    const name = localStorage.getItem(STORAGE_KEY);
    return isZone(name) ? name : null;
  } catch {
    return null; // storage blocked
  }
}

let zone = savedZone() || browserTimeZone();
const listeners = new Set();

export const getTimeZone = () => zone;

// The current zone; the calling component redraws when it changes
export function useTimeZone() {
  return useSyncExternalStore((onChange) => {
    listeners.add(onChange);
    return () => listeners.delete(onChange);
  }, getTimeZone);
}

// Asks the server where this connection is, on every page load while logged in
export async function loadTimeZone() {
  try {
    const { data } = await client.get('/api/timezone');
    const name = data?.time_zone;
    if (!isZone(name)) return;
    try {
      localStorage.setItem(STORAGE_KEY, name);
    } catch {
      // storage blocked: asked again next time anyway
    }
    if (name !== zone) {
      zone = name;
      listeners.forEach((listener) => listener());
    }
  } catch (err) {
    console.warn('Could not tell the time zone, showing times in', zone, err);
  }
}

// One formatter per zone: making them is slow, and dates are many
const partFormatters = new Map();
const WEEKDAYS = { Sun: 0, Mon: 1, Tue: 2, Wed: 3, Thu: 4, Fri: 5, Sat: 6 };

// What the zone's calendar and clock show at `date`: month 0-11 and weekday
// 0 (Sunday) to 6, like Date's own getters
export function zonedParts(date) {
  let format = partFormatters.get(zone);
  if (!format) {
    format = new Intl.DateTimeFormat('en-US', {
      timeZone: zone,
      hourCycle: 'h23',
      weekday: 'short',
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
      hour: 'numeric',
      minute: 'numeric',
      second: 'numeric',
    });
    partFormatters.set(zone, format);
  }
  const p = {};
  for (const { type, value } of format.formatToParts(new Date(date))) p[type] = value;
  return {
    year: Number(p.year),
    month: Number(p.month) - 1,
    day: Number(p.day),
    hour: Number(p.hour) % 24,
    minute: Number(p.minute),
    second: Number(p.second),
    weekday: WEEKDAYS[p.weekday],
  };
}

// How far the zone's clock is ahead of UTC at the moment `ms`, in ms
function offsetAt(ms) {
  const p = zonedParts(ms);
  return Date.UTC(p.year, p.month, p.day, p.hour, p.minute, p.second) - Math.floor(ms / 1000) * 1000;
}

// The moment the zone's clock shows this day and time. Days and months past
// the end roll over, as with new Date(year, month, day, hour, minute).
export function zonedDate(year, month, day, hour = 0, minute = 0) {
  const wall = Date.UTC(year, month, day, hour, minute);
  let at = wall - offsetAt(wall);
  at = wall - offsetAt(at); // again, for the days the clocks change
  return new Date(at);
}

// Midnight in the zone on the day of `date`
export function startOfZonedDay(date) {
  const p = zonedParts(date);
  return zonedDate(p.year, p.month, p.day);
}

// `date` written in the zone, with toLocaleString's options
export const showDate = (date, options) =>
  new Date(date).toLocaleString(dateLocale(), { ...options, timeZone: zone });

// The zone's name, for a hint next to times, when this computer's clock is
// set to another time (so the times shown would look off); null when not
export function zoneHint() {
  const now = Date.now();
  const offset = Math.round(offsetAt(now) / 60000);
  if (offset === -new Date(now).getTimezoneOffset()) return null;
  const sign = offset < 0 ? '−' : '+';
  const hours = Math.floor(Math.abs(offset) / 60);
  const minutes = Math.abs(offset) % 60;
  return `${zone.replace(/_/g, ' ')} (UTC${sign}${hours}${minutes ? `:${String(minutes).padStart(2, '0')}` : ''})`;
}
