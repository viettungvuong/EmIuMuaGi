// Date helpers for meal dates (schedules), shared by the calendar popup and the
// main page; mirrored in the mobile app's src/schedule.js. Days and times are
// the ones in the zone the IP is in (timezone.js), not this computer's clock.
import { t } from "./i18n";
import { showDate, startOfZonedDay, zonedParts } from "./timezone";

const DAY_MS = 24 * 60 * 60 * 1000;

export const startOfDay = startOfZonedDay;

// "2026-11-07": the day `date` falls on, for grouping and comparing
export function dayKey(date) {
  const { year, month, day } = zonedParts(date);
  return `${year}-${String(month + 1).padStart(2, "0")}-${String(day).padStart(2, "0")}`;
}

export const sameDay = (a, b) => dayKey(a) === dayKey(b);

// Oldest first, like the server sends them
export const byTime = (a, b) => new Date(a.scheduled_at) - new Date(b.scheduled_at);

// "Sat, 8/11, 19:00"
export const formatAt = (date) =>
  showDate(date, {
    weekday: "short",
    day: "numeric",
    month: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });

export const formatWhen = (schedule) => formatAt(schedule.scheduled_at);

// "now", "in 3h", "tomorrow", "in 4 days"
export function relativeWhen(date, now = new Date()) {
  // Rounded: a day the clocks change is 23 or 25 hours long
  const days = Math.round((startOfDay(date) - startOfDay(now)) / DAY_MS);
  if (days === 0) {
    const hours = Math.round((date - now) / (60 * 60 * 1000));
    return hours >= 1 ? t("schedule.inHours", { n: hours }) : t("schedule.now");
  }
  return days === 1 ? t("schedule.tomorrow") : t("schedule.inDays", { n: days });
}
