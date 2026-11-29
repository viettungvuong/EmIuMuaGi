import { useState, useRef, useCallback, useEffect } from 'react';
import { useNavigate } from 'react-router-dom';
import client from '../api/client';
import ScheduleModal from '../components/ScheduleModal';
import { t } from '../i18n';
import { formatAt } from '../schedule';
import { zoneHint, zonedDate, zonedParts } from '../timezone';
import '../styles/AddPage.css';

const ITEM_TYPES = [
  { value: 'clothes',        icon: '👕' },
  { value: 'food_and_drink', icon: '🧋' },
  { value: 'restaurant',     icon: '🍜' },
  { value: 'others',         icon: '📦' },
];

// items.wanted_by: which of the couple wants it
const WANTED_BY = [
  { value: 0, key: 'girl', icon: '👧' },
  { value: 1, key: 'boy',  icon: '👦' },
];

// How long the link has to stay unchanged before it is sent to the parser
const PARSE_DEBOUNCE_MS = 500;

// crypto.randomUUID only exists on https/localhost, so fall back for LAN testing
const newUuid = () =>
  crypto.randomUUID?.() ??
  '10000000-1000-4000-8000-100000000000'.replace(/[018]/g, (c) =>
    (c ^ (crypto.getRandomValues(new Uint8Array(1))[0] & (15 >> (c / 4)))).toString(16));

// Same origin as the REST calls, just over ws(s)
const parseSocketUrl = (uuid) =>
  `${window.location.protocol === 'https:' ? 'wss' : 'ws'}://${window.location.host}/api/parse/ws/${uuid}`;

// A TikTok video or share link: the server looks up where it was filmed
const isTikTokLink = (url) => {
  try {
    const { hostname, pathname } = new URL(url);
    const host = hostname.toLowerCase();
    if (host === 'vt.tiktok.com' || host === 'vm.tiktok.com') return pathname.length > 1;
    return (host === 'tiktok.com' || host.endsWith('.tiktok.com')) && /\/video\/\d+|^\/t\/\w/.test(pathname);
  } catch {
    return false;
  }
};

// A Google Maps place or share link: the server reads the address off the page
// (mirrors is_maps_link in the ai-service)
const isMapsLink = (url) => {
  try {
    const { protocol, hostname, pathname } = new URL(url);
    const host = hostname.toLowerCase();
    if (protocol !== 'http:' && protocol !== 'https:') return false;
    if (host === 'maps.app.goo.gl') return pathname.length > 1;
    if (host === 'goo.gl') return pathname.startsWith('/maps');
    if (!/^(www\.|maps\.)?google\.[a-z]{2,3}(\.[a-z]{2})?$/.test(host)) return false;
    return host.startsWith('maps.') || pathname.startsWith('/maps');
  } catch {
    return false;
  }
};

// Links the server takes a few seconds to answer for: where the answer comes from
const slowLinkSource = (url) => (isTikTokLink(url) ? 'TikTok' : isMapsLink(url) ? 'Google Maps' : null);

function sendLink(ws, seqRef, url) {
  seqRef.current += 1;
  ws.send(JSON.stringify({ seq: seqRef.current, url }));
}

// The datetime inputs show and take "YYYY-MM-DDTHH:mm" on the clock of the zone
// the IP is in (timezone.js), not this computer's
const pad = (n) => String(n).padStart(2, '0');
const toZonedInput = (date) => {
  const p = zonedParts(date);
  return `${p.year}-${pad(p.month + 1)}-${pad(p.day)}T${pad(p.hour)}:${pad(p.minute)}`;
};
const fromZonedInput = (value) => {
  const [, y, mo, d, h, mi] = value.match(/^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/) || [];
  return y ? zonedDate(+y, +mo - 1, +d, +h, +mi) : null;
};

export default function AddPage() {
  // Made up front: names the parser channel now, saved as the item's uuid later
  const [itemUuid] = useState(newUuid);
  const [itemType, setItemType] = useState('clothes');
  const [wantedBy, setWantedBy] = useState(0);
  const [form, setForm] = useState({
    item_name: '', quantity: 1, shop_name: '', buy_url: '',
    // clothes
    size: '', color: '', brand: '',
    // food_and_drink
    sugar: '', notes: '', toppings: '',
    // restaurant
    main_food: '', cuisine_type: '', address: '', time_to_eat: '',
    // others
    category: '',
    // not for restaurants: "YYYY-MM-DDTHH:mm" from the datetime inputs, in the IP's zone
    deadline_at: '', buy_at: '',
  });
  // "Pick a date": the chosen time, booked on the calendar along with the restaurant
  const [pickedAt, setPickedAt] = useState(null);
  const [pickerOpen, setPickerOpen] = useState(false);
  // What the picker shows: the couple's dates and who's who, fetched on first open
  const [calendarData, setCalendarData] = useState(null);
  const [mediaFiles, setMediaFiles] = useState([]); // { file, preview, type }
  const [dragging, setDragging] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const navigate = useNavigate();
  const fileInputRef = useRef(null);

  const socketRef = useRef(null);
  const seqRef = useRef(0);         // seq of the latest link sent, older answers are ignored
  const latestUrlRef = useRef('');  // link waiting for the socket to open
  const lastSentRef = useRef('');   // so a pasted link isn't sent again by the debounce
  const autoRef = useRef({});       // field -> value the parser last filled in
  const [lookingUp, setLookingUp] = useState(null); // "TikTok" / "Google Maps" while a slow lookup is on its way

  // Fill fields from a parser answer, leaving alone anything the user typed themselves
  const autofill = useCallback((values) => {
    // Snapshot taken outside the updater, which React may run twice
    const filledBefore = { ...autoRef.current };
    setForm((f) => {
      const next = { ...f };
      for (const [field, value] of Object.entries(values)) {
        if (value && (!f[field] || f[field] === filledBefore[field])) next[field] = value;
      }
      return next;
    });
    for (const [field, value] of Object.entries(values)) {
      if (value) autoRef.current[field] = value;
    }
  }, []);

  const queueLink = useCallback((url) => {
    if (url === lastSentRef.current) return;
    latestUrlRef.current = url;
    const ws = socketRef.current;
    if (ws?.readyState !== WebSocket.OPEN) return; // onopen sends it
    lastSentRef.current = url;
    setLookingUp(slowLinkSource(url));
    sendLink(ws, seqRef, url);
  }, []);

  // One long-lived parser channel for this item, closed when the page is left
  useEffect(() => {
    const ws = new WebSocket(parseSocketUrl(itemUuid));
    socketRef.current = ws;

    ws.onopen = () => {
      if (latestUrlRef.current) queueLink(latestUrlRef.current);
    };

    ws.onmessage = (e) => {
      const msg = JSON.parse(e.data);
      if (msg.seq !== seqRef.current) return;
      setLookingUp(null);

      const r = msg.result;
      if (!r) return;
      // "link" answers carry item_name, "tiktok" ones a place
      autofill({
        item_name: r.item_name ?? r.place_name,
        address: r.address,
        cuisine_type: r.place_type,
      });
    };

    return () => {
      ws.close();
      socketRef.current = null;
    };
  }, [itemUuid, queueLink, autofill]);

  // Once the user stops typing the link, send it down the channel
  useEffect(() => {
    const url = form.buy_url.trim();
    if (!url) return;

    const timer = setTimeout(() => queueLink(url), PARSE_DEBOUNCE_MS);
    return () => clearTimeout(timer);
  }, [form.buy_url, queueLink]);

  const onLinkChange = (e) => {
    setForm((f) => ({ ...f, buy_url: e.target.value }));
    if (!e.target.value.trim()) {
      // Link cleared: ignore whatever answer is still on its way
      seqRef.current += 1;
      latestUrlRef.current = '';
      lastSentRef.current = '';
      setLookingUp(null);
    }
  };

  // A TikTok or Google Maps link pasted into the empty field goes out at once, no debounce
  const onLinkPaste = (e) => {
    const pasted = e.clipboardData.getData('text').trim();
    if (!form.buy_url.trim() && slowLinkSource(pasted)) queueLink(pasted);
  };

  const set = (field) => (e) => setForm((f) => ({ ...f, [field]: e.target.value }));

  const openPicker = async () => {
    setPickerOpen(true);
    if (calendarData) return;
    const [schedules, me] = await Promise.all([
      client.get('/api/schedules').then((r) => r.data).catch(() => []),
      client.get('/api/me').then((r) => r.data).catch(() => null),
    ]);
    setCalendarData({ schedules, currentUser: me?.id || localStorage.getItem('username'), partnerName: me?.partner?.id });
  };

  // "Pick a date" opens the calendar right away; any other choice drops the picked time
  const onTimeToEatChange = (e) => {
    set('time_to_eat')(e);
    if (e.target.value === 'pick_date') openPicker();
    else setPickedAt(null);
  };

  // Closed without picking anything: back to "No date"
  const closePicker = useCallback(() => {
    setPickerOpen(false);
    if (!pickedAt) setForm((f) => ({ ...f, time_to_eat: '' }));
  }, [pickedAt]);

  const addFiles = useCallback((files) => {
    const accepted = Array.from(files).filter((f) =>
      f.type.startsWith('image/') || f.type.startsWith('video/')
    );
    const newEntries = accepted.map((file) => ({
      file,
      preview: URL.createObjectURL(file),
      type: file.type.startsWith('video/') ? 'video' : 'image',
    }));
    setMediaFiles((prev) => [...prev, ...newEntries]);
  }, []);

  const removeMedia = (index) => {
    setMediaFiles((prev) => {
      URL.revokeObjectURL(prev[index].preview);
      return prev.filter((_, i) => i !== index);
    });
  };

  const onDrop = (e) => {
    e.preventDefault();
    setDragging(false);
    addFiles(e.dataTransfer.files);
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!form.item_name.trim()) { setError(t('add.nameRequired')); return; }
    const picksDate = itemType === 'restaurant' && form.time_to_eat === 'pick_date';
    if (picksDate && !pickedAt) { setError(t('add.pickDateRequired')); return; }
    if (picksDate && pickedAt < new Date()) { setError(t('schedule.past')); return; }
    const timed = itemType !== 'restaurant';
    const deadlineAt = timed && form.deadline_at ? fromZonedInput(form.deadline_at) : null;
    const buyAt = timed && form.buy_at ? fromZonedInput(form.buy_at) : null;
    if ([deadlineAt, buyAt].some((at) => at && at < new Date())) { setError(t('schedule.past')); return; }
    setLoading(true);
    setError('');

    const base = {
      uuid: itemUuid,
      item_type: itemType,
      wanted_by: wantedBy,
      item_name: form.item_name.trim(),
      quantity: Number(form.quantity) || 1,
      shop_name: form.shop_name.trim() || null,
      buy_url: form.buy_url.trim() || null,
      deadline_at: deadlineAt ? deadlineAt.toISOString() : null,
      buy_at: buyAt ? buyAt.toISOString() : null,
    };

    const subtypeFields =
      itemType === 'clothes'
        ? { size: form.size || null, color: form.color || null, brand: form.brand || null }
        : itemType === 'food_and_drink'
        ? {
            sugar: form.sugar || null,
            notes: form.notes || null,
            toppings: form.toppings ? form.toppings.split(',').map((t) => t.trim()).filter(Boolean) : null,
          }
        : itemType === 'restaurant'
        ? {
            main_food: form.main_food || null,
            cuisine_type: form.cuisine_type || null,
            address: form.address || null,
            time_to_eat: form.time_to_eat || null,
            schedule: picksDate ? pickedAt.toISOString() : null,
          }
        : { category: form.category || null };

    try {
      // 1. Create the item
      const itemRes = await client.post('/api/items', { ...base, ...subtypeFields });
      const itemId = itemRes.data.id;

      // The item exists now, so its parser channel is done
      socketRef.current?.close();

      // 2. Upload media files if any
      if (mediaFiles.length > 0) {
        const formData = new FormData();
        mediaFiles.forEach((m) => formData.append('files', m.file));

        const uploadRes = await client.post(`/api/items/${itemId}/files`, formData, {
          headers: { 'Content-Type': 'multipart/form-data' },
        });

        const taskIds = uploadRes.data.task_ids || [];
        
        // 3. Polling mechanism
        if (taskIds.length > 0) {
          const pendingTasks = new Set(taskIds);

          while (pendingTasks.size > 0) {
            // Wait 1.5 seconds before polling again
            await new Promise((resolve) => setTimeout(resolve, 1500));

            for (const taskId of pendingTasks) {
              try {
                const statusRes = await client.get(`/api/items/${itemId}/tasks/${taskId}`);
                const { status } = statusRes.data;
                
                if (status === 'completed' || status === 'failed') {
                  pendingTasks.delete(taskId);
                }
              } catch (err) {
                // If it returns 404, it might have been already cleared or failed, so we evict it
                if (err.response?.status === 404) {
                  pendingTasks.delete(taskId);
                }
              }
            }
          }
        }
      }

      navigate('/');
    } catch {
      setError(t('add.failed'));
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="add-page">
      <div className="add-card">
        <div>
          <button className="back-btn" onClick={() => navigate('/')}>{t('common.back')}</button>
        </div>
        <h1 className="add-title">{t('add.title')}</h1>

        <form onSubmit={handleSubmit} className="add-form">

          {/* Who wants it */}
          <div className="field-group">
            <span className="field-label">{t('wantedBy.label')}</span>
            <div className="who-picker">
              {WANTED_BY.map((who) => (
                <button
                  key={who.key}
                  type="button"
                  className={`who-option ${who.key} ${wantedBy === who.value ? 'active' : ''}`}
                  onClick={() => setWantedBy(who.value)}
                  aria-pressed={wantedBy === who.value}
                >
                  <span className="who-icon">{who.icon}</span>
                  {t(`wantedBy.${who.key}`)}
                </button>
              ))}
            </div>
          </div>

          {/* Type selector */}
          <div className="type-tabs">
            {ITEM_TYPES.map((type) => (
              <button
                key={type.value}
                type="button"
                className={`type-tab ${itemType === type.value ? 'active' : ''}`}
                onClick={() => setItemType(type.value)}
              >
                {type.icon} {t(`types.${type.value}`)}
              </button>
            ))}
          </div>

          {/* Common fields — link first so details can be parsed from it */}
          <div className="field-group">
            <label className="field-label" htmlFor="item-url">
              {t('add.link')} {lookingUp && <span className="field-hint">{t('add.lookingUp', { source: lookingUp })}</span>}
            </label>
            <input id="item-url" type="url" className="field-input"
              placeholder={itemType === 'restaurant' ? t('add.linkPlaceholderRestaurant') : 'https://…'}
              value={form.buy_url} onChange={onLinkChange} onPaste={onLinkPaste} autoFocus />
          </div>

          <div className="field-group">
            <label className="field-label" htmlFor="item-name">{t('add.name')}</label>
            <input id="item-name" type="text" className={`field-input ${error && !form.item_name.trim() ? 'input-error' : ''}`}
              placeholder={itemType === 'restaurant' ? t('add.namePlaceholderRestaurant') : t('add.namePlaceholder')}
              value={form.item_name} onChange={set('item_name')} />
          </div>

          {/* Restaurants skip quantity / shop */}
          {itemType !== 'restaurant' && (
            <div className="field-row">
              <div className="field-group">
                <label className="field-label" htmlFor="item-qty">{t('add.quantity')}</label>
                <input id="item-qty" type="number" min="1" className="field-input"
                  value={form.quantity} onChange={set('quantity')} />
              </div>
              <div className="field-group">
                <label className="field-label" htmlFor="item-shop">{t('add.shop')}</label>
                <input id="item-shop" type="text" className="field-input"
                  placeholder={t('add.shopPlaceholder')} value={form.shop_name} onChange={set('shop_name')} />
              </div>
            </div>
          )}

          {/* Clothes fields */}
          {itemType === 'clothes' && (
            <div className="field-row">
              <div className="field-group">
                <label className="field-label">{t('add.size')}</label>
                <input type="text" className="field-input" placeholder={t('add.sizePlaceholder')}
                  value={form.size} onChange={set('size')} />
              </div>
              <div className="field-group">
                <label className="field-label">{t('add.color')}</label>
                <input type="text" className="field-input" placeholder={t('add.colorPlaceholder')}
                  value={form.color} onChange={set('color')} />
              </div>
              <div className="field-group">
                <label className="field-label">{t('add.brand')}</label>
                <input type="text" className="field-input" placeholder={t('add.brandPlaceholder')}
                  value={form.brand} onChange={set('brand')} />
              </div>
            </div>
          )}

          {/* Food & Drink fields */}
          {itemType === 'food_and_drink' && (
            <>
              <div className="field-row">
                <div className="field-group">
                  <label className="field-label">{t('add.size')}</label>
                  <input type="text" className="field-input" placeholder={t('add.sizePlaceholder')}
                    value={form.size} onChange={set('size')} />
                </div>
                <div className="field-group">
                  <label className="field-label">{t('add.sugar')}</label>
                  <input type="text" className="field-input" placeholder={t('add.sugarPlaceholder')}
                    value={form.sugar} onChange={set('sugar')} />
                </div>
              </div>
              <div className="field-group">
                <label className="field-label">{t('add.toppings')} <span className="field-hint">{t('add.toppingsHint')}</span></label>
                <input type="text" className="field-input" placeholder={t('add.toppingsPlaceholder')}
                  value={form.toppings} onChange={set('toppings')} />
              </div>
              <div className="field-group">
                <label className="field-label">{t('add.notes')}</label>
                <textarea className="field-input field-textarea" placeholder={t('add.notesPlaceholder')}
                  value={form.notes} onChange={set('notes')} rows={3} />
              </div>
            </>
          )}

          {/* Restaurant fields */}
          {itemType === 'restaurant' && (
            <>
              <div className="field-group">
                <label className="field-label">{t('add.mainFood')}</label>
                <input type="text" className="field-input" placeholder={t('add.mainFoodPlaceholder')}
                  value={form.main_food} onChange={set('main_food')} />
              </div>
              <div className="field-group">
                <label className="field-label">{t('add.cuisine')}</label>
                <input type="text" className="field-input" placeholder={t('add.cuisinePlaceholder')}
                  value={form.cuisine_type} onChange={set('cuisine_type')} />
              </div>
              <div className="field-group">
                <label className="field-label">{t('add.address')}</label>
                <input type="text" className="field-input" placeholder={t('add.addressPlaceholder')}
                  value={form.address} onChange={set('address')} />
              </div>
              <div className="field-group">
                <label className="field-label">{t('add.timeToEat')}</label>
                <select className="field-input" value={form.time_to_eat} onChange={onTimeToEatChange}>
                  <option value="">{t('add.noDate')}</option>
                  <option value="pick_date">{t('add.pickDate')}</option>
                </select>
                {form.time_to_eat === 'pick_date' && (
                  <button type="button" className={`field-input pick-date-btn ${pickedAt ? 'picked' : ''}`} onClick={openPicker}>
                    <span>📅 {pickedAt ? formatAt(pickedAt) : t('add.pickDateButton')}</span>
                    {pickedAt && <span className="pick-date-change">{t('add.change')}</span>}
                  </button>
                )}
              </div>
            </>
          )}

          {/* Others fields */}
          {itemType === 'others' && (
            <div className="field-group">
              <label className="field-label">{t('add.category')}</label>
              <input type="text" className="field-input" placeholder={t('add.categoryPlaceholder')}
                value={form.category} onChange={set('category')} />
            </div>
          )}

          {/* Deadline and time to buy, which bring nudges; not for restaurants */}
          {itemType !== 'restaurant' && (
            <>
              <div className="field-group">
                <label className="field-label">
                  {t('add.deadline')} <span className="field-hint">{t('add.deadlineHint')}</span>
                </label>
                <input type="datetime-local" className="field-input" min={toZonedInput(new Date())}
                  value={form.deadline_at} onChange={set('deadline_at')} />
              </div>
              <div className="field-group">
                <label className="field-label">
                  {t('add.buyAt')} <span className="field-hint">{t('add.buyAtHint')}</span>
                </label>
                <input type="datetime-local" className="field-input" min={toZonedInput(new Date())}
                  value={form.buy_at} onChange={set('buy_at')} />
              </div>
              {zoneHint() && <p className="field-hint">🌏 {t('schedule.zone', { zone: zoneHint() })}</p>}
            </>
          )}

          {/* ── Media Upload ── */}
          <div className="field-group">
            <label className="field-label">{t('add.media')}</label>

            <div
              className={`media-drop-zone ${dragging ? 'dragging' : ''}`}
              onClick={() => fileInputRef.current?.click()}
              onDragOver={(e) => { e.preventDefault(); setDragging(true); }}
              onDragLeave={() => setDragging(false)}
              onDrop={onDrop}
            >
              <span className="media-drop-icon">📎</span>
              <span className="media-drop-text">
                {t('add.dropText', { action: <strong>{t('add.dropAction')}</strong> })}
              </span>
              <span className="media-drop-hint">{t('add.dropHint')}</span>
            </div>

            <input
              ref={fileInputRef}
              type="file"
              accept="image/*,video/*"
              multiple
              style={{ display: 'none' }}
              onChange={(e) => addFiles(e.target.files)}
            />

            {/* Previews */}
            {mediaFiles.length > 0 && (
              <div className="media-preview-grid">
                {mediaFiles.map((m, i) => (
                  <div key={i} className="media-preview-item">
                    {m.type === 'image' ? (
                      <img src={m.preview} alt={`preview-${i}`} className="media-thumb" />
                    ) : (
                      <video src={m.preview} className="media-thumb" controls={false} muted />
                    )}
                    <button
                      type="button"
                      className="media-remove-btn"
                      onClick={(e) => { e.stopPropagation(); removeMedia(i); }}
                      title={t('common.remove')}
                    >
                      ×
                    </button>
                    {m.type === 'video' && <span className="media-video-badge">▶</span>}
                  </div>
                ))}
              </div>
            )}
          </div>

          {error && <p className="error-msg">{error}</p>}

          <button type="submit" className="add-submit-btn" disabled={loading}>
            {loading ? <span className="spinner" /> : t('add.submit')}
          </button>
        </form>
      </div>

      {pickerOpen && (
        <ScheduleModal
          restaurant={form.item_name.trim() ? { item_name: form.item_name.trim(), address: form.address } : null}
          schedules={calendarData?.schedules || []}
          currentUser={calendarData?.currentUser}
          partnerName={calendarData?.partnerName}
          initialWhen={pickedAt}
          onPick={(when) => {
            setPickedAt(when);
            setPickerOpen(false);
            setError('');
          }}
          onClose={closePicker}
        />
      )}
    </div>
  );
}
