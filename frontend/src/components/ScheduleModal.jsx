import { useEffect, useState } from "react";
import client from "../api/client";
import { serverText, t } from "../i18n";
import { dayKey, relativeWhen, sameDay, startOfDay } from "../schedule";
import { showDate, zoneHint, zonedDate, zonedParts } from "../timezone";
import "../styles/ScheduleModal.css";

// Quick picks for the time of day, in minutes after midnight
const MEALS = [
  { key: "breakfast", icon: "🌅", minutes: 8 * 60 },
  { key: "lunch", icon: "☀️", minutes: 12 * 60 },
  { key: "dinner", icon: "🌙", minutes: 19 * 60 },
];
const STEP_MINUTES = 15;

const pad = (n) => String(n).padStart(2, "0");
const hhmm = (minutes) => `${pad(Math.floor(minutes / 60))}:${pad(minutes % 60)}`;
// Minutes after midnight, on the zone's clock
const minutesOf = (date) => {
  const { hour, minute } = zonedParts(date);
  return hour * 60 + minute;
};
// The month a day falls in: { year, month } (0-11)
const monthOf = (date) => {
  const { year, month } = zonedParts(date);
  return { year, month };
};

// Six weeks, Monday first, around the month, so the grid keeps its height from
// one month to the next. Each day is its midnight in the zone.
function monthGrid({ year, month }) {
  const offset = (zonedParts(zonedDate(year, month, 1)).weekday + 6) % 7;
  return Array.from({ length: 42 }, (_, i) => zonedDate(year, month, 1 - offset + i));
}

// The calendar popup. With a restaurant it books a date there; without one
// (the Restaurant tab's banner) it only shows what's planned. With onPick (the
// Add page, before the restaurant exists) it hands the chosen time back instead
// of booking; initialWhen reopens it on the time picked before.
// `schedules` are the couple's dates, oldest first. Days and times are the
// ones in the zone the IP is in (timezone.js).
export default function ScheduleModal({ restaurant, schedules, currentUser, partnerName, onCreated, onDeleted, onPick, initialWhen, onClose }) {
  const now = new Date();
  const next = schedules.find((s) => new Date(s.scheduled_at) >= now);
  const canBook = Boolean(restaurant || onPick);

  const [month, setMonth] = useState(() => monthOf(initialWhen || now));
  const [selected, setSelected] = useState(() => startOfDay(initialWhen || now));
  const [minutes, setMinutes] = useState(() => (initialWhen ? minutesOf(initialWhen) : 19 * 60));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  // Worked out on each draw, cheap enough: the zone can change underneath
  const byDay = new Map();
  for (const s of schedules) {
    const key = dayKey(new Date(s.scheduled_at));
    byDay.set(key, [...(byDay.get(key) || []), s]);
  }

  const who = (s) => (s.username === currentUser ? "me" : "partner");
  const whoName = (s) => (s.username === currentUser ? t("schedule.you") : s.username);

  const sel = zonedParts(selected);
  const when = zonedDate(sel.year, sel.month, sel.day, Math.floor(minutes / 60), minutes % 60);
  const isPast = when < now;
  const dayEntries = byDay.get(dayKey(selected)) || [];
  const grid = monthGrid(month);
  const today = startOfDay(now);
  const zone = zoneHint();

  const shiftMonth = (by) =>
    setMonth((m) => {
      const first = new Date(Date.UTC(m.year, m.month + by, 1));
      return { year: first.getUTCFullYear(), month: first.getUTCMonth() };
    });
  const pick = (day) => {
    setSelected(day);
    const picked = monthOf(day);
    if (picked.year !== month.year || picked.month !== month.month) setMonth(picked);
    setError("");
  };
  const step = (by) => setMinutes((m) => (m + by + 24 * 60) % (24 * 60));

  const book = async () => {
    if (onPick) {
      onPick(when);
      return;
    }
    setSaving(true);
    setError("");
    try {
      const { data } = await client.post("/api/schedules", {
        restaurant_id: restaurant.id,
        scheduled_at: when.toISOString(),
      });
      onCreated(data);
    } catch (err) {
      setError(serverText(err.response?.data?.error) || t("schedule.failed"));
    } finally {
      setSaving(false);
    }
  };

  const cancel = async (id) => {
    setError("");
    try {
      await client.delete(`/api/schedules/${id}`);
      onDeleted(id);
    } catch (err) {
      setError(serverText(err.response?.data?.error) || t("common.somethingWrong"));
    }
  };

  return (
    <div className="modal-overlay" onClick={onClose}>
      <div className="modal-content schedule-modal" role="dialog" aria-label={t("schedule.title")} onClick={(e) => e.stopPropagation()}>
        <div className="schedule-head">
          <h2 className="schedule-title">📅 {t("schedule.title")}</h2>
          <button type="button" className="schedule-close" onClick={onClose} aria-label={t("schedule.close")}>×</button>
        </div>

        {restaurant && (
          <div className="schedule-restaurant">
            <span className="schedule-restaurant-icon">🍜</span>
            <div className="schedule-restaurant-info">
              <strong>{restaurant.item_name}</strong>
              {restaurant.address && <span>{restaurant.address}</span>}
            </div>
          </div>
        )}

        {next && (
          <button type="button" className="schedule-next" onClick={() => pick(startOfDay(new Date(next.scheduled_at)))}>
            <span className="schedule-next-pulse" />
            <span className="schedule-next-text">
              <span className="schedule-next-label">{t("schedule.next")}</span>
              <strong>{next.restaurant_name}</strong>
            </span>
            <span className="schedule-next-when">{relativeWhen(new Date(next.scheduled_at), now)}</span>
          </button>
        )}

        <div className="cal">
          <div className="cal-nav">
            <button type="button" onClick={() => shiftMonth(-1)} aria-label={t("schedule.prevMonth")}>‹</button>
            <span className="cal-month">{showDate(zonedDate(month.year, month.month, 1), { month: "long", year: "numeric" })}</span>
            <button type="button" onClick={() => shiftMonth(1)} aria-label={t("schedule.nextMonth")}>›</button>
          </div>

          <div className="cal-grid">
            {t("schedule.weekdays").split(" ").map((name) => (
              <span key={name} className="cal-weekday">{name}</span>
            ))}
            {grid.map((day) => {
              const entries = byDay.get(dayKey(day)) || [];
              const classes = [
                "cal-day",
                zonedParts(day).month !== month.month && "outside",
                day < today && "past",
                sameDay(day, now) && "today",
                sameDay(day, selected) && "selected",
                entries.length > 0 && "has-dates",
                next && sameDay(day, new Date(next.scheduled_at)) && "next",
              ].filter(Boolean).join(" ");
              return (
                <button type="button" key={dayKey(day)} className={classes} onClick={() => pick(day)}>
                  <span className="cal-num">{zonedParts(day).day}</span>
                  <span className="cal-dots">
                    {entries.slice(0, 3).map((s) => (
                      <i key={s.id} className={`cal-dot ${who(s)}`} />
                    ))}
                  </span>
                </button>
              );
            })}
          </div>

          <div className="cal-legend">
            <span><i className="cal-dot me" /> {t("schedule.you")}</span>
            {partnerName && <span><i className="cal-dot partner" /> {partnerName}</span>}
          </div>
        </div>

        <div className="agenda">
          <p className="agenda-day">
            {sameDay(selected, now) && `${t("schedule.today")} · `}
            {showDate(selected, { weekday: "long", day: "numeric", month: "long" })}
          </p>
          {dayEntries.length === 0 ? (
            <p className="agenda-empty">{t("schedule.empty")}</p>
          ) : (
            <ul className="agenda-list">
              {dayEntries.map((s) => {
                const at = new Date(s.scheduled_at);
                const isThis = restaurant && s.restaurant_id === restaurant.id;
                return (
                  <li key={s.id} className={`agenda-item ${who(s)} ${isThis ? "this" : ""} ${at < now ? "done" : ""}`}>
                    <span className="agenda-time">{hhmm(minutesOf(at))}</span>
                    <span className="agenda-info">
                      <strong>{s.restaurant_name}</strong>
                      {(s.main_food || s.address) && <span>{[s.main_food, s.address].filter(Boolean).join(" · ")}</span>}
                    </span>
                    <span className={`agenda-who ${who(s)}`}>{whoName(s)}</span>
                    {s.username === currentUser && (
                      <button type="button" className="agenda-cancel" onClick={() => cancel(s.id)} aria-label={t("schedule.cancel")} title={t("schedule.cancel")}>×</button>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </div>

        {canBook && (
          <div className="booking">
            <span className="booking-label">
              {t("schedule.time")}
              {zone && <span className="booking-zone"> · {t("schedule.zone", { zone })}</span>}
            </span>
            <div className="booking-row">
              <div className="meal-chips">
                {MEALS.map((meal) => (
                  <button
                    key={meal.key}
                    className={`meal-chip ${minutes === meal.minutes ? "active" : ""}`}
                    onClick={() => setMinutes(meal.minutes)}
                  >
                    {meal.icon} {t(`schedule.${meal.key}`)}
                  </button>
                ))}
              </div>
              <div className="time-stepper">
                <button type="button" onClick={() => step(-STEP_MINUTES)} aria-label={t("schedule.earlier")}>−</button>
                <span className="time-value">{hhmm(minutes)}</span>
                <button type="button" onClick={() => step(STEP_MINUTES)} aria-label={t("schedule.later")}>+</button>
              </div>
            </div>
          </div>
        )}

        {error && <p className="error-msg schedule-error">{error}</p>}

        {canBook && (
          <button type="button" className="book-btn" disabled={isPast || saving} onClick={book}>
            {saving ? (
              <span className="spinner" />
            ) : isPast ? (
              t("schedule.past")
            ) : (
              t(onPick ? "schedule.pick" : "schedule.book", {
                time: hhmm(minutes),
                date: showDate(selected, { day: "numeric", month: "numeric" }),
              })
            )}
          </button>
        )}
      </div>
    </div>
  );
}
