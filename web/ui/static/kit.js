// The pieces every page is made of.
import { h, html, render, useState, useEffect, useRef, useMemo, useCallback } from './preact.js';
export { h, html, render, useState, useEffect, useRef, useMemo, useCallback };

export const boot = JSON.parse(document.getElementById('boot').textContent);
export const fa = (boot.lang || 'fa').startsWith('fa');
/** Every text is written in both languages where it is used. */
export const T = (persian, english) => (fa ? persian : english);
export const can = (perm) => !!(boot.perms && (boot.perms.superAdmin || boot.perms[perm]));

// ---- talking to the panel ---------------------------------------------------

const form = (data) => {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(data || {})) {
    if (Array.isArray(v)) { if (v.length) v.forEach((x) => p.append(k, x)); else p.append(k, ''); }
    else if (v !== undefined && v !== null) p.append(k, v);
  }
  return p;
};

async function call(method, path, body, quiet) {
  let res;
  try {
    res = await fetch(boot.base + path, { method, body, headers: { 'X-Requested-With': 'XMLHttpRequest' }, credentials: 'same-origin' });
  } catch (e) {
    const msg = T('پنل جواب نمی‌دهد. اینترنت یا روشن بودن سرور را نگاه کن.', 'The panel does not answer. Check the connection.');
    if (!quiet) toast(msg, true);
    throw new Error(msg);
  }
  if (res.status === 401) { location.href = boot.base; throw new Error('signed out'); }
  let msg = null;
  try { msg = await res.json(); } catch (e) { /* not ours */ }
  if (!msg || msg.success === false || !res.ok) {
    let text = (msg && msg.msg) || (res.status === 403 ? T('به این بخش دسترسی نداری.', 'You do not have access to this.') : T('پنل جواب درستی نداد', 'The panel gave no usable answer') + ' (' + res.status + ')');
    // The reason is in the brackets; what is before them says nothing.
    const why = text.match(/^(?:Something went wrong|مشکلی پیش آمد|خطا[^(]*)\s*\(([\s\S]*)\)\s*$/);
    if (why) text = why[1];
    const err = new Error(text); err.obj = msg && msg.obj;
    if (!quiet) toast(text, true);
    throw err;
  }
  return msg.obj === undefined ? msg : msg.obj;
}

/** All of these throw when the panel refuses, after telling the user why. */
export const get = (path, quiet) => call('GET', path, undefined, quiet);
export const post = (path, data, quiet) => call('POST', path, data instanceof FormData ? data : form(data), quiet);
/** For endpoints that take one JSON document in a field. */
export const postJSON = (path, doc, quiet) => post(path, { data: JSON.stringify(doc) }, quiet);

/** Reads something now and again every `ms`, not while the tab is hidden. */
export function usePoll(read, ms, deps = []) {
  const [state, set] = useState({ data: null, error: '' });
  const live = useRef(true);
  const again = useCallback(async () => {
    try { const data = await read(); if (live.current) set({ data, error: '' }); }
    catch (e) { if (live.current) set((s) => ({ data: s.data, error: e.message })); }
  }, deps);
  useEffect(() => {
    live.current = true;
    let timer;
    const tick = async () => { if (!document.hidden) await again(); if (live.current && ms) timer = setTimeout(tick, ms); };
    tick();
    return () => { live.current = false; clearTimeout(timer); };
  }, [again, ms]);
  return [state.data, again, state.error];
}

// ---- numbers and dates ------------------------------------------------------

export function bytes(n, digits = 2) {
  n = Number(n) || 0;
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return (i < 2 ? Math.round(n) : Number(n.toFixed(n >= 100 ? 0 : digits))) + ' ' + units[i];
}
export const mbps = (bytesPerSecond) => { const v = (Number(bytesPerSecond) || 0) * 8 / 1e6; return v >= 100 ? v.toFixed(0) : v.toFixed(1); };
export const GB = 1073741824;
export const DAY = 86400000;
export const num = (n) => Number(n || 0).toLocaleString('en');
export function since(seconds) {
  const d = Math.floor(seconds / 86400), hr = Math.floor(seconds / 3600), m = Math.floor(seconds / 60);
  if (d) return T(d + ' روز', d + ' days'); if (hr) return T(hr + ' ساعت', hr + ' hours'); return T(m + ' دقیقه', m + ' minutes');
}
export const date = (ms) => new Intl.DateTimeFormat(fa ? 'fa-IR-u-nu-latn' : 'en', { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(ms));
export const day = (ms) => new Intl.DateTimeFormat(fa ? 'fa-IR-u-nu-latn' : 'en', { dateStyle: 'medium' }).format(new Date(ms));
export const random = (n, set = 'abcdefghijklmnopqrstuvwxyz0123456789') => [...crypto.getRandomValues(new Uint32Array(n))].map((x) => set[x % set.length]).join('');
export const parse = (text, other) => { try { const v = JSON.parse(text); return v === null ? other : v; } catch (e) { return other; } };

// ---- small parts ------------------------------------------------------------

const ICONS = {
  shop: 'M4 9h16l-1.500-5h-13ZM5 9v11h14V9M9 20v-6h6v6',
  dash: 'M4 14a8 8 0 1 1 16 0M12 14l4-5M4 18h16', inb: 'M12 4v10M8 10l4 4 4-4M4 15v4h16v-4', out: 'M12 14V4M8 8l4-4 4 4M4 15v4h16v-4',
  usr: 'M9 11.500a3.500 3.500 0 1 0 0-7 3.500 3.500 0 0 0 0 7ZM3 20c0-4 3-6 6-6s6 2 6 6M16 5a3.500 3.500 0 0 1 0 6.500M18 15c2 .8 3 2.500 3 5',
  tun: 'M5 14.500a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5ZM19 14.500a2.500 2.500 0 1 0 0-5 2.500 2.500 0 0 0 0 5ZM7 10.500c3-4 7-4 10 0M7 13.500c3 4 7 4 10 0',
  srv: 'M5 4h14v7H5ZM5 13h14v7H5ZM8.500 7.500h.01M8.500 16.500h.01', rt: 'M4 6h5l6 12h5M4 18h5l2-4M13 10l2-4h5', bot: 'M21 4 3 11l6 2.500L18 7l-7 8v5l3-4 4 3Z',
  set: 'M4 7h9M17 7h3M4 17h3M11 17h9M15 9a2 2 0 1 0 0-4 2 2 0 0 0 0 4ZM9 19a2 2 0 1 0 0-4 2 2 0 0 0 0 4Z', log: 'M5 5h14M5 10h14M5 15h9M5 20h6',
  qr: 'M4 4h6v6H4ZM14 4h6v6h-6ZM4 14h6v6H4ZM14 14h2v2M20 14v6h-6', copy: 'M9 9h11v11H9ZM15 9V4H4v11h5', edit: 'm4 20 1-5L16 4l4 4L9 19Z', down: 'm6 9 6 6 6-6',
  zap: 'M13 3 5 14h6l-1 7 8-11h-6Z', del: 'M5 7h14M10 7V4h4v3M7 7l1 13h8l1-13M10 11v5M14 11v5', plus: 'M12 5v14M5 12h14', x: 'm6 6 12 12M18 6 6 18', more: 'M12 6h.01M12 12h.01M12 18h.01',
  reset: 'M5 12a7 7 0 1 0 2-5M5 4v4h4', file: 'M6 3h8l4 4v14H6ZM14 3v4h4', up: 'm6 15 6-6 6 6', sun: 'M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8ZM12 3v2M12 19v2M3 12h2M19 12h2M5.600 5.600 7 7M17 17l1.400 1.400M18.400 5.600 17 7M7 17l-1.400 1.400',
  moon: 'M20 14A8 8 0 1 1 10 4a6.500 6.500 0 0 0 10 10Z', exit: 'M14 4h5v16h-5M10 8l-4 4 4 4M6 12h9', pause: 'M8 5v14M16 5v14', play: 'M7 4v16l13-8Z',
};
export const Icon = ({ n }) => html`<svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d=${ICONS[n] || ''} /></svg>`;

/** A button that shows it is working while what it started has not finished. */
export function Btn({ on, icon, kind = '', label, children, disabled, ...rest }) {
  const [busy, set] = useState(false);
  const alive = useRef(true); useEffect(() => () => { alive.current = false; }, []);
  const run = async (e) => {
    if (!on || busy) return;
    e.stopPropagation();
    const r = on(e);
    if (r && r.then) { set(true); try { await r; } catch (err) { /* already told */ } if (alive.current) set(false); }
  };
  return html`<button type="button" class=${'b ' + kind + (children ? '' : ' ic') + (busy ? ' busy' : '')} aria-label=${label} title=${label} aria-busy=${busy} disabled=${disabled || busy} onClick=${run} ...${rest}>${icon && html`<${Icon} n=${icon} />`}${children}</button>`;
}
export const Switch = ({ on, set, label, disabled }) => html`<input type="checkbox" class="sw" role="switch" checked=${!!on} disabled=${disabled} aria-label=${label} onClick=${(e) => e.stopPropagation()} onChange=${(e) => set(e.target.checked)} />`;
export const Dot = ({ on, bad }) => html`<span class=${'dot' + (bad ? ' bad' : on ? ' on' : '')}></span>`;
export const Ltr = ({ children, cls = '' }) => html`<span class=${'ltr ' + cls}>${children}</span>`;
export const Empty = ({ children }) => html`<div class="empty">${children}</div>`;
export const Note = ({ children, bad }) => html`<p class=${'note' + (bad ? ' bad' : '')}>${children}</p>`;

export const PROTO = {
  vless: ['VLESS', 'p1'], vmess: ['VMess', 'p2'], trojan: ['Trojan', 'p3'], shadowsocks: ['Shadowsocks', 'p4'], hysteria: ['Hysteria2', 'p5'], hysteria2: ['Hysteria2', 'p5'], tuic: ['TUIC', 'p6'],
  naive: ['NaiveProxy', 'p6'], anytls: ['AnyTLS', 'p3'], wireguard: ['WireGuard', 'p7'], 'wg-c': ['WireGuard', 'p7'], awg: ['AmneziaWG', 'p7'], openvpn: ['OpenVPN', 'p8'], openconnect: ['OpenConnect', 'p8'],
  sstp: ['SSTP', 'p8'], l2tp: ['L2TP', 'p8'], pptp: ['PPTP', 'p8'], ikev2: ['IKEv2', 'p8'], gre: ['GRE', 'p4'], mtproto: ['MTProto', 'p2'], ssh: ['SSH', 'p4'], mixed: ['SOCKS + HTTP', 'p4'], http: ['HTTP', 'p4'], tunnel: ['Dokodemo', 'p4'], tun: ['TUN', 'p4'],
};
export const protoName = (p) => (PROTO[p] || [p])[0];
export const Proto = ({ p }) => html`<span class=${'tag ' + (PROTO[p] || [p, 'p4'])[1]}>${protoName(p)}</span>`;

/** Label above, control, hint or error below. */
export const Field = ({ label, hint, error, children, wide }) => html`<label class=${'field' + (wide ? ' wide' : '')}><span>${label}</span>${children}${error ? html`<em role="alert">${error}</em>` : hint ? html`<small>${hint}</small>` : ''}</label>`;
export const Input = ({ v, set, ltr, ...rest }) => html`<input class=${'in' + (ltr ? ' ltr' : '')} value=${v ?? ''} onInput=${(e) => set(rest.type === 'number' ? (e.target.value === '' ? '' : Number(e.target.value)) : e.target.value)} autocomplete="off" ...${rest} />`;
export const Select = ({ v, set, options, ...rest }) => html`<select class="in" value=${v} onChange=${(e) => set(e.target.value)} ...${rest}>${options.map((o) => { const [k, t] = Array.isArray(o) ? o : [o, o]; return html`<option value=${k} selected=${String(k) === String(v)}>${t}</option>`; })}</select>`;
export const Check = ({ on, set, children, hint }) => html`<label class="check"><input type="checkbox" checked=${!!on} onChange=${(e) => set(e.target.checked)} /><span>${children}${hint && html`<small>${hint}</small>`}</span></label>`;
export const Area = ({ v, set, rows = 4, ...rest }) => html`<textarea class="in ltr" rows=${rows} spellcheck="false" value=${v ?? ''} onInput=${(e) => set(e.target.value)} ...${rest}></textarea>`;

/** JSON with a word about what is wrong with it. */
export function Json({ v, set, rows = 14 }) {
  let error = '';
  try { if (String(v || '').trim()) JSON.parse(v); } catch (e) { error = e.message; }
  return html`<div><${Area} v=${v} set=${set} rows=${rows} />${error && html`<p class="note bad ltr">${error}</p>`}</div>`;
}

export const Tabs = ({ tabs, v, set }) => html`<div class="tabs" role="tablist">${tabs.filter(Boolean).map(([k, t]) => html`<button type="button" role="tab" aria-selected=${k === v} onClick=${() => set(k)}>${t}</button>`)}</div>`;

export const Meter = ({ used, total }) => { const p = total ? Math.min(100, used / total * 100) : 0; return html`<span class=${'use' + (p > 90 ? ' hot' : '')}><i><u style=${'width:' + p + '%'}></u></i></span>`; };

export function Qr({ text, size = 220 }) {
  const ref = useRef();
  useEffect(() => {
    let off = false;
    const draw = () => { if (!off && ref.current) try { new window.QRious({ element: ref.current, value: text, size: size * 2, level: text.length > 900 ? 'L' : 'M' }); } catch (e) { ref.current.replaceWith(T('این کانفیگ برای QR بلند است', 'Too long for a QR code')); } };
    if (window.QRious) draw(); else { const s = document.createElement('script'); s.src = new URL('./qrious.js', import.meta.url); s.onload = draw; document.head.append(s); }
    return () => { off = true; };
  }, [text]);
  return html`<div class="qr"><canvas ref=${ref} style=${`width:${size}px;height:${size}px`}></canvas></div>`;
}

// ---- messages, dialogs -----------------------------------------------------

let box;
export function toast(text, bad) {
  if (!box) { box = document.createElement('div'); box.className = 'toasts'; box.setAttribute('role', 'status'); document.body.append(box); }
  const e = document.createElement('div'); e.className = 'toast' + (bad ? ' bad' : ''); e.textContent = text;
  // A dialog lies above everything else, so what it causes has to be told inside it.
  const open = [...document.querySelectorAll('dialog[open]')].pop();
  (open || document.body).append(box); box.append(e);
  setTimeout(() => e.remove(), bad ? 7000 : 2600);
}
export const ok = (text) => toast(text || T('انجام شد', 'Done'));

export async function copy(text) {
  try { await navigator.clipboard.writeText(text); }
  catch (e) { // plain http has no clipboard
    const t = document.createElement('textarea'); t.value = text; t.style.cssText = 'position:fixed;opacity:0';
    (([...document.querySelectorAll('dialog[open]')].pop()) || document.body).append(t); t.select(); document.execCommand('copy'); t.remove();
  }
  ok(T('کپی شد', 'Copied'));
}
export function download(name, text, type = 'text/plain') {
  const a = document.createElement('a'); a.href = URL.createObjectURL(text instanceof Blob ? text : new Blob([text], { type })); a.download = name; a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 4000);
}

export function Modal({ title, close, children, foot, wide }) {
  const ref = useRef();
  useEffect(() => { const d = ref.current, back = document.activeElement; d.showModal(); return () => { d.close(); if (back && back.focus) back.focus(); }; }, []);
  return html`<dialog ref=${ref} class=${wide ? 'wide' : ''} onCancel=${(e) => { e.preventDefault(); close(); }} aria-label=${title}>
    <header><h2>${title}</h2><${Btn} icon="x" label=${T('بستن', 'Close')} on=${close} /></header>
    <div class="body">${children}</div>${foot && html`<footer>${foot}</footer>`}</dialog>`;
}

let ask;
/** Asks before something that cannot be taken back. */
export const confirm = (text, yes, danger = true) => new Promise((done) => ask({ text, yes, danger, done }));
export function Asker() {
  const [q, set] = useState(null); ask = set;
  if (!q) return null;
  const end = (v) => { set(null); q.done(v); };
  return html`<${Modal} title=${T('مطمئنی؟', 'Are you sure?')} close=${() => end(false)} foot=${html`<${Btn} kind=${q.danger ? 'danger' : 'main'} on=${() => end(true)}>${q.yes}<//><${Btn} on=${() => end(false)}>${T('انصراف', 'Cancel')}<//>`}><p style="margin:0">${q.text}</p><//>`;
}
/** A small menu of the things done less often. */
export function Menu({ items, label = T('بیشتر', 'More') }) {
  const [open, set] = useState(false); const ref = useRef();
  useEffect(() => { if (!open) return; const off = (e) => { if (e.type === 'keydown' ? e.key === 'Escape' : !ref.current.contains(e.target)) set(false); }; document.addEventListener('pointerdown', off); document.addEventListener('keydown', off); return () => { document.removeEventListener('pointerdown', off); document.removeEventListener('keydown', off); }; }, [open]);
  return html`<span class="menu" ref=${ref}><${Btn} icon="more" label=${label} aria-expanded=${open} on=${() => set(!open)} />${open && html`<div role="menu">${items.filter(Boolean).map(([text, on, bad]) => html`<button type="button" role="menuitem" class=${bad ? 'bad' : ''} onClick=${() => { set(false); Promise.resolve(on()).catch(() => {}); }}>${text}</button>`)}</div>`}</span>`;
}
