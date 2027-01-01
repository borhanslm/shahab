import { html, useState, useMemo, useEffect, T, boot, can, get, post, postJSON, usePoll, bytes, mbps, GB, DAY, day, date, num, random, Btn, Switch, Dot, Ltr, Proto, protoName, Empty, Note, Modal, Field, Input, Select, Check, Tabs, Menu, Meter, Qr, confirm, ok, copy, download } from './kit.js';

/** How long an account still has: a date, or days from its first use. */
export function left(ms) {
  ms = Number(ms) || 0;
  if (!ms) return T('بدون انقضا', 'No expiry');
  if (ms < 0) return Math.round(-ms / DAY) + T(' روز از اولین اتصال', ' days from first use');
  const d = (ms - Date.now()) / DAY;
  if (d <= 0) return html`<span style="color:var(--bad)">${T('تمام شد', 'Expired')}</span>`;
  return html`<span title=${date(ms)} style=${d < 3 ? 'color:var(--down)' : ''}>${d < 1 ? Math.ceil(d * 24) + T(' ساعت', ' hours') : Math.ceil(d) + T(' روز', ' days')}</span>`;
}

// ---- what is handed to a customer -----------------------------------------

export function LinksModal({ email, close }) {
  const [d, , error] = usePoll(() => get('panel/api/inbounds/clientLinks/' + encodeURIComponent(email)), 0);
  const [at, setAt] = useState('sub');
  const name = (l) => { try { if (l.startsWith('vmess://')) return JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(l.slice(8)), (c) => c.charCodeAt(0)))).ps; return decodeURIComponent(l.split('#')[1] || '') || l.split(':')[0]; } catch (e) { return l.split(':')[0]; } };
  if (!d) return html`<${Modal} title=${email} close=${close}>${error || '...'}<//>`;
  const text = at === 'sub' ? d.sub : d.links[at];
  return html`<${Modal} title=${email} close=${close}>
    ${!d.sub && !d.links.length && !d.files.length && html`<${Note}>${T('این کاربر هنوز روی هیچ اینباندی نیست.', 'This user is on no inbound yet.')}<//>`}
    ${text && html`<${Qr} text=${text} /><p style="text-align:center;font-weight:600;margin:0 0 10px">${at === 'sub' ? T('سابسکریپشن، همهٔ کانفیگ‌ها با هم', 'Subscription, all configs in one') : name(text)}</p><code class="code">${text}</code>
      <div class="btns" style="margin:12px 0 18px"><${Btn} kind="main" icon="copy" on=${() => copy(text)}>${T('کپی', 'Copy')}<//>${d.links.length > 1 && html`<${Btn} on=${() => copy(d.links.join('\n'))}>${T('کپی همهٔ کانفیگ‌ها', 'Copy all configs')}<//>`}${at === 'sub' && html`<a class="b" style="text-decoration:none" href=${d.sub} target="_blank" rel="noopener">${T('باز کردن صفحهٔ کاربر', "Open the user's page")}</a>`}</div>`}
    <div class="list">${d.sub && html`<div class="item"><b>${T('سابسکریپشن', 'Subscription')}</b><span class="end"><${Btn} icon="qr" label="QR" on=${() => setAt('sub')} /></span></div>`}
      ${d.links.map((l, i) => html`<div class="item" key=${i}><${Proto} p=${{ ss: 'shadowsocks', hy2: 'hysteria2' }[l.split(':')[0]] || l.split(/[:+]/)[0]} /><span>${name(l)}</span><span class="end"><${Btn} icon="copy" label=${T('کپی', 'Copy')} on=${() => copy(l)} /><${Btn} icon="qr" label="QR" on=${() => setAt(i)} /></span></div>`)}
      ${d.files.map((f) => html`<div class="item" key=${f.name}><b>${f.label}</b><span class="end"><${Btn} icon="file" on=${() => download(f.name, f.data)}>${T('دانلود', 'Download')}<//></span></div>`)}${(d.logins || []).map((l) => html`<div class="item" key=${'l' + l.label}><b>${l.label}</b><span class="ltr">${l.user} / ${l.password}</span><span class="end"><${Btn} icon="copy" label=${T('کپی', 'Copy')} on=${() => copy([l.host + (l.port ? ':' + l.port : ''), l.user, l.password, l.secret].filter(Boolean).join('\n'))} /></span></div>`)}</div><//>`;
}

// ---- making and changing ---------------------------------------------------

const KEEP = ['limitHwid', 'trafficResetDay', 'resetWeekday', 'resetMax', 'group', 'forwardedPorts', 'wgDeviceLimit', 'tgId'];
export const body = (r) => ({ email: r.email, enable: r.enable !== false, subId: r.subId, comment: r.comment || '', totalGB: r.totalGB || 0, expiryTime: r.expiryTime || 0, limitIp: r.limitIp || 0, reset: r.reset || 0, trafficReset: r.trafficReset || '',
  speedLimitDown: r.speedLimitDown ?? null, speedLimitUp: r.speedLimitUp ?? null, userLimitOverride: r.userLimitOverride ?? null, ...Object.fromEntries(KEEP.map((k) => [k, r[k] || (/group|forwarded/.test(k) ? '' : 0)])) });
export const saveUser = (entry, ids) => post('panel/api/inbounds/saveAccount', { settings: JSON.stringify({ clients: [entry] }), ...(ids.length ? { inboundIds: ids } : { noInbounds: true }) });

export function UserForm({ row, close, done }) {
  const fresh = !row;
  const [all] = usePoll(() => get('panel/api/clients/assignable'), 0);
  const [plans] = usePoll(() => (fresh && can('createClient') ? get('panel/api/client-templates', true) : Promise.resolve([])), 0);
  const r0 = row || {}, exp = Number(r0.expiryTime) || 0;
  const [f, set] = useState({ email: r0.email || random(8), gb: r0.totalGB ? +(r0.totalGB / GB).toFixed(2) : 0, days: exp > 0 ? Math.max(0, Math.ceil((exp - Date.now()) / DAY)) : Math.round(-exp / DAY), late: fresh ? true : exp < 0, ip: r0.limitIp || 0, comment: r0.comment || '', enable: r0.enable !== false,
    renew: r0.reset || 0, subId: r0.subId || random(16), tgId: r0.tgId || '', speed: r0.speedLimitDown == null ? '' : +(r0.speedLimitDown * 8 / 1000).toFixed(1), limitHwid: r0.limitHwid || 0, cycle: r0.trafficReset || '' });
  const [ids, setIds] = useState(row ? (row.memberships || []).map((m) => m.inboundId) : null), [touched, setTouched] = useState(false), [tab, setTab] = useState('main');
  const on = (k) => (v) => { if (k === 'days' || k === 'late') setTouched(true); set((x) => ({ ...x, [k]: v })); };
  const list = all || [], picked = ids || list.filter((i) => i.enable !== false).map((i) => i.inboundId);
  const error = !/^[^\s/\\?#]{1,64}$/.test(f.email) ? T('اسم را بدون فاصله بنویس.', 'Write the name without spaces.') : '';
  const save = async () => {
    const days = Number(f.days) || 0;
    const expiry = !fresh && !touched ? exp : !days ? 0 : f.late ? -days * DAY : Date.now() + days * DAY;
    const entry = { ...body({ ...r0, email: f.email.trim(), subId: f.subId, comment: f.comment, enable: f.enable, totalGB: Math.round((Number(f.gb) || 0) * GB), expiryTime: expiry, limitIp: Number(f.ip) || 0, reset: Number(f.renew) || 0, tgId: Number(f.tgId) || 0, limitHwid: Number(f.limitHwid) || 0, trafficReset: f.cycle }) };
    const sp = f.speed === '' ? null : Math.round(Number(f.speed) * 1000 / 8); entry.speedLimitDown = sp; entry.speedLimitUp = sp;
    await saveUser(entry, picked); ok(fresh ? T('کاربر ساخته شد', 'User made') : T('ذخیره شد', 'Saved')); done(entry); close();
  };
  const plan = (id) => { const p = (plans || []).find((x) => String(x.id) === id); if (p) { setTouched(true); set((x) => ({ ...x, gb: +(p.totalGb / GB).toFixed(2), days: p.expiryDays, ip: p.limitIp, comment: p.comment || x.comment })); } };
  return html`<${Modal} title=${fresh ? T('کاربر جدید', 'New user') : f.email} close=${close} foot=${html`<${Btn} kind="main" disabled=${!!error || !all} on=${save}>${fresh ? T('بساز', 'Make') : T('ذخیره', 'Save')}<//><${Btn} on=${close}>${T('انصراف', 'Cancel')}<//>`}>
    <${Tabs} v=${tab} set=${setTab} tabs=${[['main', T('اصلی', 'Main')], ['in', T('اینباندها', 'Inbounds') + ' (' + picked.length + ')'], ['more', T('بیشتر', 'More')]]} />
    ${tab === 'main' && html`<div class="fields">
      ${fresh && plans && plans.length > 0 && html`<${Field} wide label=${T('بستهٔ آماده', 'Ready plan')}><${Select} v="" set=${plan} options=${[['', T('انتخاب کن', 'Choose')], ...plans.map((p) => [p.id, p.name])]} /><//>`}
      <${Field} label=${T('اسم', 'Name')} error=${error}><${Input} ltr v=${f.email} set=${on('email')} disabled=${!fresh} /><//><${Field} label=${T('یادداشت', 'Note')}><${Input} v=${f.comment} set=${on('comment')} /><//>
      <${Field} label=${T('حجم (گیگ)', 'Traffic (GB)')} hint=${T('۰ یعنی نامحدود', '0 is unlimited')}><${Input} ltr type="number" min="0" step="any" v=${f.gb} set=${on('gb')} /><//><${Field} label=${T('مدت (روز)', 'Days')} hint=${T('۰ یعنی بدون انقضا', '0 never expires')}><${Input} ltr type="number" min="0" v=${f.days} set=${on('days')} /><//>
      <div class="wide"><${Check} on=${f.late} set=${on('late')}>${T('زمان از اولین اتصال حساب شود', 'Count the days from the first connection')}<//><${Check} on=${f.enable} set=${on('enable')}>${T('فعال', 'Active')}<//></div></div>`}
    ${tab === 'in' && html`<div class="btns" style="margin-bottom:10px"><${Btn} on=${() => setIds(list.map((i) => i.inboundId))}>${T('همه', 'All')}<//><${Btn} on=${() => setIds([])}>${T('هیچ‌کدام', 'None')}<//></div>${list.map((i) => html`<${Check} key=${i.inboundId} on=${picked.includes(i.inboundId)} set=${(v) => setIds(v ? [...picked, i.inboundId] : picked.filter((x) => x !== i.inboundId))}><${Proto} p=${i.protocol} /> ${i.remark} <${Ltr}>${i.port}<//><//>`)}${!list.length && html`<${Note}>${T('هنوز اینباندی نیست.', 'There are no inbounds yet.')}<//>`}`}
    ${tab === 'more' && html`<div class="fields"><${Field} label=${T('تعداد آی‌پی هم‌زمان', 'IPs at once')} hint=${T('۰ یعنی بدون محدودیت', '0 is unlimited')}><${Input} ltr type="number" min="0" v=${f.ip} set=${on('ip')} /><//><${Field} label=${T('تعداد دستگاه', 'Devices')} hint=${T('برای برنامه‌هایی که شناسهٔ دستگاه می‌فرستند', 'For programs that send a device id')}><${Input} ltr type="number" min="0" v=${f.limitHwid} set=${on('limitHwid')} /><//>
      <${Field} label=${T('سقف سرعت (مگابیت)', 'Speed limit (Mbps)')} hint=${T('خالی یعنی مثل اینباند', 'Empty follows the inbound')}><${Input} ltr type="number" min="0" step="any" v=${f.speed} set=${on('speed')} /><//><${Field} label=${T('تمدید خودکار (روز)', 'Renew by itself (days)')} hint=${T('۰ یعنی خاموش', '0 is off')}><${Input} ltr type="number" min="0" v=${f.renew} set=${on('renew')} /><//>
      <${Field} label=${T('صفرشدن حجم', 'Reset traffic')}><${Select} v=${f.cycle} set=${on('cycle')} options=${[['', T('هیچ‌وقت', 'Never')], ['daily', T('هر روز', 'Daily')], ['weekly', T('هر هفته', 'Weekly')], ['monthly', T('هر ماه', 'Monthly')]]} /><//><${Field} label=${T('آیدی عددی تلگرام', 'Telegram id')}><${Input} ltr v=${f.tgId} set=${on('tgId')} inputmode="numeric" /><//>
      <${Field} wide label=${T('شناسهٔ سابسکریپشن', 'Subscription id')} hint=${T('اگر عوض شود، لینک قبلی از کار می‌افتد.', 'Changing it breaks the old link.')}><${Input} ltr v=${f.subId} set=${on('subId')} /><//></div>`}
  <//>`;
}

function Many({ close, done }) {
  const [all] = usePoll(() => get('panel/api/clients/assignable'), 0);
  const [f, set] = useState({ prefix: 'user', from: 1, n: 10, gb: 30, days: 30, late: true }), [at, setAt] = useState(0), [made, setMade] = useState(null);
  const on = (k) => (v) => set((o) => ({ ...o, [k]: v }));
  const make = async () => {
    const out = [], ids = all.map((i) => i.inboundId);
    for (let i = 0; i < f.n; i++) { const email = f.prefix + (Number(f.from) + i), e = body({ email, subId: random(16), totalGB: Math.round(f.gb * GB), expiryTime: !f.days ? 0 : f.late ? -f.days * DAY : Date.now() + f.days * DAY }); await saveUser(e, ids); const l = await get('panel/api/inbounds/clientLinks/' + encodeURIComponent(email)); out.push(email + '\n' + (l.sub || l.links.join('\n'))); setAt(i + 1); }
    setMade(out); done();
  };
  return html`<${Modal} title=${T('ساخت گروهی', 'Make many')} close=${close} foot=${made ? html`<${Btn} kind="main" icon="copy" on=${() => copy(made.join('\n\n'))}>${T('کپی همه', 'Copy all')}<//><${Btn} icon="file" on=${() => download('users.txt', made.join('\n\n'))}>${T('دانلود فایل', 'Download')}<//>` : html`<${Btn} kind="main" disabled=${!all || !f.prefix || !(f.n > 0 && f.n <= 500)} on=${make}>${at ? at + ' / ' + f.n : T('بساز', 'Make')}<//>`}>
    ${made ? html`<${Note}>${made.length + T(' کاربر ساخته شد.', ' users made.')}<//>` : html`<div class="fields"><${Field} label=${T('اول اسم‌ها', 'Names start with')}><${Input} ltr v=${f.prefix} set=${on('prefix')} /><//><${Field} label=${T('از شمارهٔ', 'From number')}><${Input} ltr type="number" v=${f.from} set=${on('from')} /><//><${Field} label=${T('چند کاربر', 'How many')}><${Input} ltr type="number" min="1" max="500" v=${f.n} set=${on('n')} /><//><${Field} label=${T('حجم (گیگ)', 'Traffic (GB)')}><${Input} ltr type="number" min="0" v=${f.gb} set=${on('gb')} /><//><${Field} label=${T('مدت (روز)', 'Days')}><${Input} ltr type="number" min="0" v=${f.days} set=${on('days')} /><//><div class="wide"><${Check} on=${f.late} set=${on('late')}>${T('زمان از اولین اتصال حساب شود', 'Count the days from the first connection')}<//></div></div>`}<//>`;
}

// ---- the page --------------------------------------------------------------

export function UserRow() { return null; }

const SIZE = 50;
export function Users() {
  const [q, setQ] = useState(''), [ask, setAsk] = useState(''), [page, setPage] = useState(1), [sort, setSort] = useState('newest'), [pick, setPick] = useState([]), [dialog, setDialog] = useState(null);
  useEffect(() => { const t = setTimeout(() => { setAsk(q); setPage(1); }, 300); return () => clearTimeout(t); }, [q]);
  const [d, again, error] = usePoll(() => get(`panel/api/clients/list?page=${page}&size=${SIZE}&search=${encodeURIComponent(ask)}&sort=${sort}`, true), 10000, [page, ask, sort]);
  const [online] = usePoll(() => post('panel/api/inbounds/onlines', {}, true), 5000), [rates] = usePoll(() => post('panel/api/inbounds/clientRates', {}, true), 5000);
  const on = useMemo(() => new Set(online || []), [online]), rows = (d && d.rows) || [], close = () => setDialog(null), edit = can('editClient');
  const idsOf = (r) => (r.memberships || []).map((m) => m.inboundId);
  const change = async (r, patch, text) => { await saveUser({ ...body(r), ...patch }, idsOf(r)); if (text) ok(text); await again(); };
  const renew = async (r) => { // the same length and traffic as before, from now
    const t = Number(r.expiryTime) || 0, len = r.reset > 0 ? r.reset * DAY : 30 * DAY;
    await post('panel/api/inbounds/resetAccountTraffic/' + encodeURIComponent(r.email), {}, true);
    await change(r, { enable: true, expiryTime: t <= 0 ? t : Math.max(Date.now(), t) + len }, r.email + T(' تمدید شد', ' renewed'));
  };
  const remove = async (r) => { const ids = idsOf(r); for (const id of ids) await post(`panel/api/inbounds/${id}/delClientByEmail/${encodeURIComponent(r.email)}`, {}, true).catch(() => {}); await post('panel/api/inbounds/delAccount/' + encodeURIComponent(r.email), {}, true).catch((e) => { if (!/not found|پیدا/i.test(e.message)) throw e; }); await post('panel/api/nodes/nodeMemberships/del/' + encodeURIComponent(r.email), {}, true).catch(() => {}); };
  const chosen = rows.filter((r) => pick.includes(r.email));
  const each = async (f, text) => { let n = 0; for (const r of chosen) { await f(r); n++; } setPick([]); ok(n + text); await again(); };
  const pages = Math.max(1, Math.ceil(((d && d.total) || 0) / SIZE));
  return html`<div class="box"><div class="hd"><input class="in" type="search" placeholder=${T('جست‌وجوی اسم یا یادداشت', 'Search name or note')} aria-label=${T('جست‌وجو', 'Search')} value=${q} onInput=${(e) => setQ(e.target.value)} />
      <div style="width:190px"><${Select} v=${sort} set=${setSort} aria-label=${T('ترتیب', 'Order')} options=${[['newest', T('تازه‌ترین', 'Newest')], ['expiry', T('نزدیک‌ترین انقضا', 'Expiring first')], ['usage', T('پرمصرف‌ترین', 'Most traffic')], ['name', T('اسم', 'Name')]]} /></div>
      ${can('createClient') && html`<div class="end"><${Btn} kind="main" icon="plus" on=${() => setDialog(['new'])}>${T('کاربر جدید', 'New user')}<//><${Btn} on=${() => setDialog(['many'])}>${T('ساخت گروهی', 'Make many')}<//></div>`}</div>
    ${chosen.length > 0 && html`<div class="warn btns" style="align-items:center"><b>${chosen.length + T(' کاربر انتخاب شده', ' selected')}</b>
      ${edit && html`<${Btn} on=${() => each((r) => saveUser({ ...body(r), expiryTime: !r.expiryTime ? 0 : r.expiryTime < 0 ? r.expiryTime - 30 * DAY : Math.max(Date.now(), r.expiryTime) + 30 * DAY }, idsOf(r)), T(' کاربر ۳۰ روز اضافه گرفت', ' users got 30 more days'))}>${T('+۳۰ روز', '+30 days')}<//><${Btn} on=${() => each((r) => saveUser({ ...body(r), totalGB: r.totalGB ? r.totalGB + 10 * GB : 0 }, idsOf(r)), T(' کاربر ۱۰ گیگ اضافه گرفت', ' users got 10 GB more'))}>${T('+۱۰ گیگ', '+10 GB')}<//><${Btn} on=${() => each((r) => saveUser({ ...body(r), enable: true }, idsOf(r)), T(' کاربر فعال شد', ' users are on'))}>${T('فعال', 'On')}<//><${Btn} on=${() => each((r) => saveUser({ ...body(r), enable: false }, idsOf(r)), T(' کاربر خاموش شد', ' users are off'))}>${T('خاموش', 'Off')}<//>`}
      ${can('deleteClient') && html`<${Btn} kind="red" on=${async () => { if (await confirm(chosen.length + T(' کاربر برای همیشه پاک شوند؟', ' users: delete them for good?'), T('پاک کن', 'Delete'))) await each(remove, T(' کاربر پاک شد', ' users deleted')); }}>${T('پاک‌کردن', 'Delete')}<//>`}</div>`}
    ${error && !d && html`<${Empty}>${error}<//>`}${d && !rows.length && html`<${Empty}>${ask ? T('کاربری با این اسم پیدا نشد.', 'No user matches.') : T('هنوز کاربری نداری.', 'No users yet.')}<//>`}
    ${rows.length > 0 && html`<div class="scroll"><table class="t"><thead><tr><th><input type="checkbox" style="accent-color:var(--brand);width:17px;height:17px" aria-label=${T('انتخاب همه', 'Select all')} checked=${chosen.length === rows.length} onChange=${(e) => setPick(e.target.checked ? rows.map((r) => r.email) : [])} /></th><th></th><th>${T('اسم', 'Name')}</th><th>${T('مصرف', 'Used')}</th><th></th><th>${T('زمان', 'Time left')}</th><th>${T('سرعت', 'Speed')}</th><th>${T('اینباند', 'Inbounds')}</th><th></th></tr></thead><tbody>
      ${rows.map((r) => { const used = r.up + r.down, rt = (rates || {})[r.email] || {}, sp = (rt.upBps || 0) + (rt.downBps || 0); return html`<tr key=${r.email} class=${r.enable ? '' : 'off'}><td class="keep"><input type="checkbox" style="accent-color:var(--brand);width:17px;height:17px" aria-label=${T('انتخاب ', 'Select ') + r.email} checked=${pick.includes(r.email)} onChange=${(e) => setPick(e.target.checked ? [...pick, r.email] : pick.filter((x) => x !== r.email))} /></td>
        <td class="keep"><${Switch} on=${r.enable} disabled=${!edit} label=${T('روشن یا خاموش: ', 'On or off: ') + r.email} set=${(v) => change(r, { enable: v }, r.email + (v ? T(' فعال شد', ' is on') : T(' خاموش شد', ' is off'))).catch(() => again())} /></td>
        <td><${Dot} on=${on.has(r.email)} /><${Ltr} cls="nm">${r.email}<//>${r.comment && html` <span class="note">${r.comment}</span>`}</td><td><${Meter} used=${used} total=${r.totalGB} /></td><td class="ltr">${bytes(used)} / ${r.totalGB ? bytes(r.totalGB) : '∞'}</td><td>${left(r.expiryTime)}</td><td class="ltr">${sp > 0 ? mbps(sp) + ' Mbps' : ''}</td><td>${(r.memberships || []).length + (r.nodeMemberships || []).length}</td>
        <td class="keep acts-cell"><div class="acts"><${Btn} icon="qr" label=${T('لینک و QR', 'Link and QR')} on=${() => setDialog(['links', r.email])} />${edit && html`<${Btn} icon="edit" label=${T('ویرایش', 'Edit')} on=${() => setDialog(['edit', r])} />`}
          <${Menu} items=${[edit && [T('تمدید با همان بسته', 'Renew the same plan'), () => renew(r)], edit && [T('صفرکردن مصرف', 'Reset traffic'), async () => { await post('panel/api/inbounds/resetAccountTraffic/' + encodeURIComponent(r.email)); ok(); again(); }], [T('آی‌پی‌ها', 'IP addresses'), async () => setDialog(['ips', r.email, await post('panel/api/inbounds/clientIps/' + encodeURIComponent(r.email))])], can('deleteClient') && [T('پاک‌کردن', 'Delete'), async () => { if (await confirm(T(`«${r.email}» و آمار مصرفش برای همیشه پاک شود؟`, `Delete "${r.email}" and its history for good?`), T('پاک کن', 'Delete'))) { await remove(r); ok(T('پاک شد', 'Deleted')); again(); } }, true]]} /></div></td></tr>`; })}</tbody></table></div>`}
    ${pages > 1 && html`<div class="pages"><${Btn} disabled=${page <= 1} on=${() => setPage(page - 1)}>${T('قبلی', 'Back')}<//><span>${page} / ${pages}</span><${Btn} disabled=${page >= pages} on=${() => setPage(page + 1)}>${T('بعدی', 'Next')}<//></div>`}</div>
    ${dialog && dialog[0] === 'new' && html`<${UserForm} close=${close} done=${(e) => { again(); setTimeout(() => setDialog(['links', e.email]), 50); }} />`}${dialog && dialog[0] === 'edit' && html`<${UserForm} row=${dialog[1]} close=${close} done=${again} />`}
    ${dialog && dialog[0] === 'many' && html`<${Many} close=${close} done=${again} />`}${dialog && dialog[0] === 'links' && html`<${LinksModal} email=${dialog[1]} close=${close} />`}
    ${dialog && dialog[0] === 'ips' && html`<${Modal} title=${T('آی‌پی‌های ', 'Addresses of ') + dialog[1]} close=${close} foot=${html`<${Btn} on=${async () => { await post('panel/api/inbounds/clearClientIps/' + encodeURIComponent(dialog[1])); ok(); close(); }}>${T('پاک‌کردن فهرست', 'Clear the list')}<//>`}><code class="code">${Array.isArray(dialog[2]) ? dialog[2].map((x) => (typeof x === 'string' ? x : JSON.stringify(x))).join('\n') || '-' : String((dialog[2] && dialog[2].msg) || dialog[2] || '-')}</code><//>`}`;
}
