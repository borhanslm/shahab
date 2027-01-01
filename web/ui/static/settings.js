import { html, useState, useEffect, useRef, T, boot, can, get, post, postJSON, usePoll, random, date, parse, Btn, Dot, Ltr, Empty, Note, Modal, Field, Input, Select, Check, Area, Tabs, Qr, Switch, confirm, ok, toast, copy } from './kit.js';

/** All settings, with only what was changed on top of what is stored. */
export function useSettings() {
  const [all, set] = useState(null), [error, setError] = useState('');
  const load = async () => { try { set(await post('panel/setting/all', {}, true)); } catch (e) { setError(e.message); } };
  useEffect(() => { load(); }, []);
  const save = async (patch, text) => { const now = await post('panel/setting/all', {}, true), next = { ...now, ...patch }; await post('panel/setting/update', next); set(next); if (text !== false) ok(text || T('ذخیره شد', 'Saved')); };
  return { all, error, save, load };
}
/** A form over some of the settings. */
export function SetForm({ s, fields, note, after, button }) {
  const [f, set] = useState({}), v = (k) => (k in f ? f[k] : s.all[k]), on = (k) => (x) => set((o) => ({ ...o, [k]: x }));
  const draw = (x) => { const [k, label, kind, hint, more = {}] = x; if (more.when && !more.when(v)) return null; if (kind === 'check') return html`<div class="wide" key=${k}><${Check} on=${v(k)} set=${on(k)} hint=${hint}>${label}<//></div>`;
    return html`<${Field} key=${k} wide=${more.wide || kind === 'area'} label=${label} hint=${hint}>${kind === 'select' ? html`<${Select} v=${v(k)} set=${on(k)} options=${more.options} />` : kind === 'area' ? html`<textarea class=${'in' + (more.rtl ? '' : ' ltr')} rows=${more.rows || 3} value=${v(k) ?? ''} onInput=${(e) => on(k)(e.target.value)}></textarea>` : html`<${Input} ltr=${!more.rtl} type=${kind || 'text'} v=${v(k)} set=${on(k)} placeholder=${more.ph} autocomplete=${kind === 'password' ? 'new-password' : 'off'} />`}<//>`; };
  return html`<div>${note && html`<p class="note" style="margin-bottom:14px">${note}</p>`}<div class="fields" style="max-width:760px">${fields.map(draw)}</div>
    <div class="btns" style="margin-top:16px"><${Btn} kind="main" on=${async () => { await s.save(f); set({}); if (after) await after(f); }}>${button || T('ذخیره', 'Save')}<//></div></div>`;
}

/** The panel leaves for a moment; go where it will be when it is back. */
export async function restartPanel(to) {
  if (!await confirm(T('پنل چند ثانیه بسته می‌شود. کاربرها قطع نمی‌شوند مگر سرویس‌های VPN جدا.', 'The panel goes away for some seconds.'), T('ری‌استارت پنل', 'Restart the panel'), false)) return;
  await post('panel/setting/restartPanel'); toast(T('پنل در حال ری‌استارت است', 'The panel is restarting'));
  setTimeout(() => { location.href = to || location.href; }, 9000);
}
const address = (x) => `${x.webCertFile ? 'https' : 'http'}://${x.webDomain || location.hostname}:${x.webPort}${x.webBasePath}`;

// ---- domain and certificate ------------------------------------------------

function Domain({ s }) {
  const [st, again] = usePoll(() => get('panel/setting/ssl/status', true), 20000), [run, rerun] = usePoll(() => get('panel/setting/ssl/run-status', true), 2000), [links] = usePoll(() => (can('accessXraySettings') ? get('panel/api/links/all', true) : Promise.resolve(null)), 0);
  const [panel, setPanel] = useState(''), [sub, setSub] = useState(s.all.subDomain || ''), [how, setHow] = useState('auto'), [token, setToken] = useState(''), [waiting, setWaiting] = useState(null);
  const good = (d) => /^[a-z0-9-]+(\.[a-z0-9-]+)+$/i.test(d), entry = links && links.servers.find((x) => x.role === 'iran' && links.links.some((l) => l.enable && l.entryId === x.id));
  useEffect(() => { // once issued, put it to use
    if (!waiting || !run || run.running || !run.done) return;
    setWaiting(null);
    if (run.failed) return toast(run.summary || T('گواهی گرفته نشد', 'The certificate was not issued'), true);
    (async () => { await post('panel/setting/ssl/use-managed', { targets: waiting.both ? ['panel', 'subscription'] : ['panel'] }); ok(T('گواهی گرفته شد. پنل را ری‌استارت کن تا با دامنه باز شود.', 'Issued. Restart the panel to use it.')); again(); })();
  }, [run, waiting]);
  const go = async () => {
    const p = panel.trim().toLowerCase(), q = sub.trim().toLowerCase();
    if (p && !good(p) || q && !good(q)) return toast(T('دامنه را کامل بنویس، مثل panel.example.com', 'Write the whole domain, like panel.example.com'), true);
    if (q !== (s.all.subDomain || '')) {
      // With a tunnel the name belongs to the Iran server, and the address and port in the
      // links follow that server. Without one it is this server's own.
      await s.save({ subDomain: entry ? '' : q, subURI: '' }, false);
      if (entry && q) await postJSON('panel/api/links/server/save', { ...entry, facts: undefined, hasSecret: undefined, public: q, secret: '' });
    }
    if (!p) return ok();
    const cf = how === 'cloudflare-dns', names = cf && q && q !== p ? [p, q] : [p];
    const pick = cf ? { challenge: 'cloudflare-dns' } : await post('panel/setting/ssl/suggest', { identifiers: names });
    if (!pick.challenge) throw toast(pick.reason || T('راهی برای گرفتن گواهی این دامنه پیدا نشد', 'No way to get a certificate for this domain'), true);
    await post('panel/setting/ssl/start', { identifiers: names, challenge: pick.challenge, op: 'issue', cloudflareToken: token }); setWaiting({ both: names.includes(q) || q === p }); await rerun();
  };
  const a = st && st.active;
  return html`<div class="grid"><div class="box c8"><div class="hd"><h2>${T('دامنه و SSL', 'Domain and SSL')}</h2>${a && st.usedByPanel && html`<span class="live end">${T('فعال', 'Active')}</span>`}</div>
    <div class="form"><${Field} label=${T('دامنهٔ پنل', "The panel's domain")} hint=${T('اول آن را به آی‌پی همین سرور وصل کن.', 'Point it at this server first.')}><${Input} ltr v=${panel} set=${setPanel} placeholder=${(a && (a.identifiers || [])[0]) || 'panel.example.com'} /><//>
      <${Field} label=${T('دامنهٔ کانفیگ‌ها و سابسکریپشن', 'Domain of configs and subscriptions')} hint=${entry ? T('این را به آی‌پی سرور ایران وصل کن. داخل همهٔ کانفیگ‌ها و لینک‌ها می‌آید.', 'Point it at the Iran server. It goes into every config and link.') : T('داخل لینک سابسکریپشن می‌آید.', 'It goes into the subscription link.')}><${Input} ltr v=${sub} set=${setSub} placeholder="sub.example.com" /><//>
      <${Field} label=${T('روش گرفتن گواهی', 'How to get the certificate')}><${Select} v=${how} set=${setHow} options=${[['auto', T('خودکار، با پورت ۸۰ این سرور', 'Automatic, over port 80')], ['cloudflare-dns', T('کلودفلر، بدون نیاز به پورت', 'Cloudflare, no port needed')]]} /><//>
      ${how === 'cloudflare-dns' && html`<${Field} label=${T('توکن کلودفلر', 'Cloudflare token')} hint=${T('با اجازهٔ Zone:Read و DNS:Edit', 'With Zone:Read and DNS:Edit')}><${Input} ltr type="password" v=${token} set=${setToken} autocomplete="new-password" /><//>`}
      <div class="btns"><${Btn} kind="main" disabled=${run && run.running} on=${go}>${panel ? T('ذخیره و گرفتن SSL', 'Save and get SSL') : T('ذخیره', 'Save')}<//>${a && html`<${Btn} on=${() => restartPanel(address(s.all))}>${T('ری‌استارت پنل', 'Restart the panel')}<//>`}</div></div>
    ${run && (run.running || waiting || (run.done && run.failed)) && html`<div style="margin-top:16px"><pre>${(run.steps || []).map((x) => (x.ok ? '✓ ' : x.warn ? '! ' : '✗ ') + x.name + ' ' + (x.msg || '')).join('\n') || run.summary}</pre></div>`}</div>
    <div class="box c4"><div class="hd"><h2>${T('گواهی فعلی', 'Current certificate')}</h2></div>${a ? html`<dl class="kv"><dt>${T('دامنه', 'Domain')}</dt><dd class="ltr">${(a.identifiers || a.names || []).join(', ')}</dd><dt>${T('تا', 'Until')}</dt><dd>${a.notAfter ? date(typeof a.notAfter === 'number' ? a.notAfter : Date.parse(a.notAfter)) : ''}</dd><dt>${T('روی پنل', 'On the panel')}</dt><dd>${st.usedByPanel ? T('بله', 'Yes') : T('نه', 'No')}</dd><dt>${T('روی سابسکریپشن', 'On subscriptions')}</dt><dd>${st.usedBySub ? T('بله', 'Yes') : T('نه', 'No')}</dd></dl>
      <div class="btns">${!st.usedByPanel && html`<${Btn} on=${async () => { await post('panel/setting/ssl/use-managed', { targets: ['panel'] }); ok(); again(); s.load(); }}>${T('روی پنل بگذار', 'Use on the panel')}<//>`}${!st.usedBySub && html`<${Btn} on=${async () => { await post('panel/setting/ssl/use-managed', { targets: ['subscription'] }); ok(); again(); s.load(); }}>${T('روی سابسکریپشن بگذار', 'Use on subscriptions')}<//>`}</div>` : html`<${Note}>${T('هنوز گواهی گرفته نشده. پنل بدون آن هم با آی‌پی کار می‌کند.', 'None yet. The panel works without one, by its address.')}<//>`}</div></div>`;
}

// ---- backup ----------------------------------------------------------------

function Backup({ s }) {
  const [found, setFound] = useState(null), [over, setOver] = useState(false), input = useRef();
  const look = async (file) => { if (!file) return; const d = new FormData(); d.append('db', file); try { setFound({ file, ...(await post('panel/api/server/previewBackup', d)) }); } catch (e) { /* told */ } input.current.value = ''; };
  const restore = async () => { const d = new FormData(); d.append('db', found.file); const r = await post('panel/api/server/importForeignDB', d); ok(r.inbounds + T(' اینباند و ', ' inbounds and ') + r.clients + T(' کاربر برگشت', ' users restored')); setFound(null); setTimeout(() => location.reload(), 2500); };
  return html`<div class="grid"><div class="box c8"><div class="hd"><h2>${T('برگرداندن بکاپ', 'Restore a backup')}</h2></div>
      <label class="drop" style=${over ? 'border-color:var(--brand)' : ''} onDragOver=${(e) => { e.preventDefault(); setOver(true); }} onDragLeave=${() => setOver(false)} onDrop=${(e) => { e.preventDefault(); setOver(false); look(e.dataTransfer.files[0]); }}><input ref=${input} type="file" accept=".db,.sqlite,.sqlite3" onChange=${(e) => look(e.target.files[0])} /><b>${T('فایل بکاپ را انتخاب کن یا بینداز اینجا', 'Choose the backup file, or drop it here')}</b><span class="note">${T('بکاپ UniQue، 3x-ui یا خود شهاب (پسوند db)', 'A backup of UniQue, 3x-ui or this panel (.db)')}</span></label>
      <p class="note" style="margin-top:12px">${T('کاربرها، حجم‌ها و کانفیگ‌ها برمی‌گردند. پورت، آدرس، رمز ورود و تانل‌های همین پنل عوض نمی‌شوند.', 'Users, usage and configs come back. The port, address, sign-in and tunnels of this panel stay.')}</p></div>
    <div class="box c4"><div class="hd"><h2>${T('گرفتن بکاپ', 'Make a backup')}</h2></div><div class="btns"><a class="b main" style="text-decoration:none" href=${boot.base + 'panel/api/server/getDb'}>${T('دانلود بکاپ', 'Download')}</a>${s.all.tgBotEnable && html`<${Btn} on=${async () => { await fetch(boot.base + 'panel/api/backuptotgbot'); ok(T('به تلگرام فرستاده شد', 'Sent to Telegram')); }}>${T('فرستادن به تلگرام', 'Send to Telegram')}<//>`}</div>
      <p class="note" style="margin:12px 0">${T('فایل بکاپ رمز کاربرها را هم دارد؛ جای امن نگهش دار.', "The file holds your users' secrets; keep it safe.")}</p><${Check} on=${s.all.tgBotBackup} set=${(v) => s.save({ tgBotBackup: v }).catch(() => {})}>${T('ربات هر بار با گزارش، بکاپ هم بفرستد', 'The bot sends a backup with every report')}<//></div>
    ${found && html`<${Modal} title=${T('این بکاپ برگردد؟', 'Restore this backup?')} close=${() => setFound(null)} foot=${html`<${Btn} kind="danger" on=${restore}>${T('برگردان', 'Restore')}<//><${Btn} on=${() => setFound(null)}>${T('انصراف', 'Cancel')}<//>`}><dl class="kv"><dt>${T('اینباند', 'Inbounds')}</dt><dd>${found.inbounds}</dd><dt>${T('کاربر', 'Users')}</dt><dd>${found.clients}</dd></dl>${found.names.length > 0 && html`<p class="note">${found.names.filter(Boolean).join(T('، ', ', '))}</p>`}<div class="warn" style="margin:14px 0 0">${T('اینباندها و کاربرهای فعلی این پنل با محتوای بکاپ عوض می‌شوند.', 'The current inbounds and users of this panel are replaced.')}</div><//>`}</div>`;
}

// ---- sign-in ---------------------------------------------------------------

function Account() {
  const [f, set] = useState({ newUsername: boot.user.name, oldPassword: '', newPassword: '', again: '' }), on = (k) => (v) => set((o) => ({ ...o, [k]: v })), [two, setTwo] = useState(boot.user.twoFactor), [secret, setSecret] = useState(''), [code, setCode] = useState('');
  const save = async () => { if (f.newPassword !== f.again) return toast(T('تکرار رمز یکی نیست.', 'The passwords differ.'), true); if (f.newPassword.length < 8) return toast(T('رمز حداقل ۸ حرف باشد.', 'At least 8 characters.'), true); await post('panel/setting/updateUser', { oldUsername: boot.user.name, oldPassword: f.oldPassword, newUsername: f.newUsername, newPassword: f.newPassword }); ok(T('عوض شد. دوباره وارد شو.', 'Changed. Sign in again.')); setTimeout(() => { location.href = boot.base + 'logout'; }, 1500); };
  const flip = async (enable) => { await post('panel/setting/twoFactor', { enable, token: secret, code }); setTwo(enable); setSecret(''); setCode(''); ok(enable ? T('ورود دومرحله‌ای روشن شد', 'Two-factor is on') : T('ورود دومرحله‌ای خاموش شد', 'Two-factor is off')); };
  return html`<div class="grid"><div class="box c7"><div class="hd"><h2>${T('نام کاربری و رمز', 'Username and password')}</h2></div><div class="fields"><${Field} label=${T('نام کاربری', 'Username')}><${Input} ltr v=${f.newUsername} set=${on('newUsername')} /><//><${Field} label=${T('رمز فعلی', 'Current password')}><${Input} ltr type="password" v=${f.oldPassword} set=${on('oldPassword')} autocomplete="current-password" /><//><${Field} label=${T('رمز جدید', 'New password')}><${Input} ltr type="password" v=${f.newPassword} set=${on('newPassword')} autocomplete="new-password" /><//><${Field} label=${T('تکرار رمز جدید', 'New password again')}><${Input} ltr type="password" v=${f.again} set=${on('again')} autocomplete="new-password" /><//></div><div class="btns" style="margin-top:14px"><${Btn} kind="main" on=${save}>${T('عوض کن', 'Change')}<//></div></div>
    <div class="box c5"><div class="hd"><h2>${T('ورود دومرحله‌ای', 'Two-factor sign-in')}</h2>${two && html`<span class="live end">${T('روشن', 'On')}</span>`}</div>
      ${!two && !secret && html`<${Note}>${T('با روشن‌شدنش، برای ورود کد برنامهٔ Authenticator هم لازم است.', 'Signing in then also takes a code from an authenticator app.')}<//><div class="btns" style="margin-top:12px"><${Btn} kind="main" on=${() => setSecret(random(32, 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'))}>${T('روشن کن', 'Switch on')}<//></div>`}
      ${(secret || two) && html`${secret && html`<${Qr} text=${`otpauth://totp/${encodeURIComponent(boot.brand)}:${encodeURIComponent(boot.user.name)}?secret=${secret}&issuer=${encodeURIComponent(boot.brand)}`} size=${170} /><code class="code">${secret}</code>`}<${Field} label=${T('کد ۶ رقمی برنامه', 'The 6-digit code')}><${Input} ltr v=${code} set=${setCode} inputmode="numeric" maxlength="6" /><//><div class="btns" style="margin-top:12px"><${Btn} kind=${two ? 'red' : 'main'} disabled=${code.length !== 6} on=${() => flip(!two)}>${two ? T('خاموش کن', 'Switch off') : T('تأیید و روشن‌کردن', 'Confirm')}<//></div>`}</div></div>`;
}

// ---- VPN services, update --------------------------------------------------

function Services() {
  const [d, again] = usePoll(() => get('panel/core/status', true), 6000), [cat] = usePoll(() => get('panel/core/catalog', true), 0), [run, rerun] = usePoll(() => get('panel/core/provision-status', true), 3000), [log, setLog] = useState(null);
  if (!d) return html`<div class="box"><${Empty}>...<//></div>`;
  const state = (c) => ({ running: [T('روشن', 'On'), 1], stopped: [T('خاموش', 'Off'), 0], idle: [T('بدون کاربر', 'Idle'), 0], error: [T('خطا', 'Error'), 0, 1], not_installed: [T('نصب نشده', 'Not installed'), 0] }[c.state] || [c.state, 0]);
  return html`<div class="box"><div class="hd"><h2>${T('سرویس‌های VPN جدا از Xray', 'VPN services beside Xray')}</h2><div class="end"><${Btn} kind=${d.provisioned ? '' : 'main'} disabled=${run && run.running} on=${async () => { await post('panel/core/provision'); await rerun(); }}>${d.provisioned ? T('نصب دوباره', 'Install again') : T('نصب همه', 'Install all')}<//><${Btn} on=${async () => { await post('panel/core/restart-all'); ok(); again(); }}>${T('ری‌استارت همه', 'Restart all')}<//></div></div>
    <p class="note" style="margin-bottom:12px">${T('برای OpenVPN، L2TP، IKEv2، OpenConnect و بقیه. اگر فقط کانفیگ‌های Xray می‌فروشی لازم نیست.', 'For OpenVPN, L2TP, IKEv2, OpenConnect and the like. Not needed for Xray configs.')}</p>
    ${run && (run.running || (run.steps || []).length > 0) && html`<pre style="margin-bottom:12px">${(run.steps || []).map((x) => (x.ok ? '✓ ' : x.warn ? '! ' : '✗ ') + x.name + ' ' + (x.msg || '')).join('\n')}${run.running ? '\n…' : ''}</pre>`}
    <div class="scroll"><table class="t"><thead><tr><th>${T('سرویس', 'Service')}</th><th>${T('وضعیت', 'State')}</th><th>${T('اینباند', 'Inbounds')}</th><th></th></tr></thead><tbody>${(d.cores || []).map((c) => { const [t, on, bad] = state(c); return html`<tr key=${c.name}><td class="nm ltr">${c.name}</td><td title=${c.detail}><${Dot} on=${on} bad=${bad} />${t}</td><td>${c.inbounds}</td><td class="acts-cell"><div class="acts"><${Btn} on=${async () => { await post('panel/core/restart/' + c.name); ok(); again(); }}>${T('ری‌استارت', 'Restart')}<//><${Btn} on=${async () => { const r = await get('panel/core/logs/' + c.name); setLog([c.name, typeof r === 'string' ? r : (r.logs || r.log || JSON.stringify(r, null, 1))]); }}>${T('لاگ', 'Log')}<//></div></td></tr>`; })}</tbody></table></div></div>
    ${log && html`<${Modal} wide title=${log[0]} close=${() => setLog(null)}><pre style="max-height:60vh">${Array.isArray(log[1]) ? log[1].join('\n') : log[1]}</pre><//>`}`;
}

function Update() {
  const [u, again] = usePoll(() => get('panel/api/server/checkUpdate', true), 0), [p] = usePoll(() => get('panel/api/server/updateProgress', true), 3000), [geo] = usePoll(() => get('panel/api/server/geofileStatus', true), 0);
  return html`<div class="grid"><div class="box c8"><div class="hd"><h2>${T('نسخهٔ پنل', 'Panel version')}</h2><${Ltr} cls="end"><b>${boot.version}</b><//></div>
    ${!u ? html`<${Note}>${T('در حال بررسی', 'Checking')}<//>` : u.available ? html`<p style="margin:0 0 10px">${T('نسخهٔ تازه: ', 'New version: ')}<b class="ltr">${u.latest}</b></p>${u.notes && html`<pre style="white-space:pre-wrap">${u.notes}</pre>`}<div class="btns" style="margin-top:12px"><${Btn} kind="main" on=${async () => { if (await confirm(T('پنل به‌روز و ری‌استارت می‌شود. از قبل خودش بکاپ می‌گیرد.', 'The panel updates and restarts. It makes a backup first.'), T('به‌روز کن', 'Update'), false)) { await post('panel/api/server/updatePanel'); toast(T('شروع شد', 'Started')); } }}>${T('به‌روزرسانی', 'Update')}<//></div>` : html`<${Note}>${T('پنل به‌روز است.', 'The panel is up to date.')}<//><div class="btns" style="margin-top:12px"><${Btn} on=${async () => { await get('panel/api/server/checkUpdate?force=1', true).catch(() => {}); await again(); }}>${T('بررسی دوباره', 'Check again')}<//></div>`}
    ${p && (p.running || p.stage || p.phase) && html`<p class="note">${p.message || p.stage || p.phase}</p>`}</div>
    <div class="box c4"><div class="hd"><h2>${T('فهرست سایت‌ها و کشورها', 'Site and country lists')}</h2></div><${Note}>${T('برای روتینگ و بستن سایت‌ها استفاده می‌شوند.', 'Used for routing and blocking.')}<//><div class="btns" style="margin-top:12px"><${Btn} on=${async () => { await post('panel/api/server/updateGeofile'); ok(T('به‌روز شد', 'Updated')); }}>${T('به‌روز کن', 'Update')}<//></div></div></div>`;
}

// ---- the page --------------------------------------------------------------

export function Settings() {
  const s = useSettings(), may = can('accessPanelSettings'), first = may ? 'domain' : 'services', [tab, setTab] = useState((location.hash || '').slice(1) || first);
  const pick = (t) => { setTab(t); history.replaceState(null, '', '#' + t); };
  if (may && !s.all) return html`<${Empty}>${s.error || '...'}<//>`;
  const box = (x) => html`<div class="box">${x}</div>`;
  return html`<${Tabs} v=${tab} set=${pick} tabs=${[may && ['domain', T('دامنه و SSL', 'Domain and SSL')], can('manageOverview') && may && ['backup', T('بکاپ', 'Backup')], may && ['account', T('ورود و امنیت', 'Sign-in')], may && ['panel', T('پنل', 'Panel')], may && ['sub', T('سابسکریپشن', 'Subscription')], may && ['block', T('بستن سایت', 'Blocking')], may && ['notify', T('اعلان‌ها', 'Notices')], can('accessCoreSettings') && ['services', T('سرویس‌های VPN', 'VPN services')], can('manageOverview') && ['update', T('به‌روزرسانی', 'Update')]]} />
    ${tab === 'domain' && may && html`<${Domain} s=${s} />`}${tab === 'backup' && html`<${Backup} s=${s} />`}${tab === 'account' && html`<${Account} />`}${tab === 'services' && html`<${Services} />`}${tab === 'update' && html`<${Update} />`}
    ${tab === 'panel' && html`<div class="grid"><div class="box c12"><${SetForm} s=${s} fields=${[['brandName', T('اسم پنل', 'Panel name'), 'text', '', { rtl: 1, ph: 'شهاب' }], ['accentColor', T('رنگ اصلی', 'Main colour'), 'color'], ['dashboardMessage', T('پیام بالای داشبورد', 'Message on the dashboard'), 'area', '', { rtl: 1, rows: 2 }],
      ['webPort', T('پورت پنل', 'Panel port'), 'number'], ['webBasePath', T('مسیر پنل', 'Panel path'), 'text', T('مثل /admin-x7/. با / شروع و تمام شود.', 'Like /admin-x7/. Starts and ends with /.')], ['webListen', T('فقط روی این آی‌پی باز شود', 'Listen only on'), 'text', T('خالی یعنی همه', 'Empty means all')], ['webDomain', T('فقط با این دامنه باز شود', 'Answer only to this domain'), 'text', T('اگر پرش کنی، پنل با آی‌پی باز نمی‌شود.', 'If set, the panel no longer opens by its address.')], ['sessionMaxAge', T('خروج خودکار بعد از (دقیقه)', 'Sign out after (minutes)'), 'number'], ['timeLocation', T('منطقهٔ زمانی', 'Time zone'), 'text', '', { ph: 'Asia/Tehran' }]]} after=${(f) => { if (['webPort', 'webBasePath', 'webListen', 'webDomain'].some((k) => k in f)) return restartPanel(address({ ...s.all, ...f })); if ('brandName' in f || 'accentColor' in f) location.reload(); }} /></div></div>`}
    ${tab === 'sub' && box(html`<${SetForm} s=${s} fields=${[['subEnable', T('سابسکریپشن روشن باشد', 'Subscriptions on'), 'check'], ['subTitle', T('اسم در برنامهٔ کاربر', "Name in the user's program"), 'text', '', { rtl: 1 }], ['subUpdates', T('به‌روزرسانی هر چند ساعت', 'Update every (hours)'), 'number'], ['subPort', T('پورت', 'Port'), 'number', T('اگر تانل داری، این پورت هم باید روی سرور ایران باز باشد.', 'With a tunnel, this port has to be open on the Iran server too.')], ['subPath', T('مسیر', 'Path')], ['subURI', T('آدرس دلخواه لینک', 'Own link address'), 'text', T('خالی یعنی خودکار', 'Empty is automatic'), { wide: 1 }], ['subSupportUrl', T('لینک پشتیبانی', 'Support link'), 'text', '', { ph: 'https://t.me/...' }], ['subAnnounce', T('پیام برای کاربرها', 'Notice to users'), 'text', '', { rtl: 1 }], ['subShowInfo', T('حجم و زمان باقی‌مانده در اسم کانفیگ بیاید', 'Show what is left in the config names'), 'check'], ['subEncrypt', T('محتوا کدشده فرستاده شود (پیشنهادی)', 'Encode the content (best)'), 'check'], ['subJsonEnable', T('خروجی JSON', 'JSON output'), 'check'], ['subClashEnable', T('خروجی Clash', 'Clash output'), 'check'], ['subBalancerEnable', T('لینک‌های کمکی', 'Mirror links'), 'check'], ['subBalancerUrls', T('آدرس‌های کمکی', 'Mirrors'), 'text', T('با ویرگول جدا کن', 'Separate with commas'), { wide: 1, when: (v) => v('subBalancerEnable') }], ['happLinkEnable', T('دکمهٔ برنامهٔ Happ', 'Happ button'), 'check']]} after=${(f) => { if (['subEnable', 'subPort', 'subPath', 'subJsonEnable', 'subClashEnable', 'subTitle', 'subUpdates', 'subAnnounce', 'subSupportUrl', 'subShowInfo', 'subEncrypt'].some((k) => k in f)) return restartPanel(); }} />`)}
    ${tab === 'block' && box(html`<${FeatureForm} fields=${[['pornBlockEnable', T('بستن سایت‌های بزرگسال برای همه', 'Block adult sites for everybody'), 'check'], ['blockedSites', T('سایت‌های دیگر', 'Other sites'), 'area', T('هر کدام در یک خط', 'One per line'), { rows: 6 }]]} note=${T('روی خود سرور اعمال می‌شود و همهٔ کانفیگ‌ها را شامل می‌شود.', 'Applied on the server, for every config.')} />`)}
    ${tab === 'notify' && box(html`<${FeatureForm} fields=${[['discordEnable', T('دیسکورد', 'Discord'), 'check'], ['discordWebhookUrl', 'Webhook URL', 'text', '', { wide: 1, when: (v) => v('discordEnable') }], ['smtpEnable', T('ایمیل', 'E-mail'), 'check'], ...[['smtpHost', T('سرور SMTP', 'SMTP server')], ['smtpPort', T('پورت', 'Port'), 'number'], ['smtpUsername', T('نام کاربری', 'Username')], ['smtpPassword', T('رمز', 'Password'), 'password'], ['smtpFrom', T('از', 'From')], ['smtpTo', T('به', 'To')]].map((x) => [x[0], x[1], x[2] || 'text', '', { when: (v) => v('smtpEnable') }])]} test=${[['discordEnable', 'test-discord', T('تست دیسکورد', 'Test Discord')], ['smtpEnable', 'test-email', T('تست ایمیل', 'Test e-mail')]]} note=${T('اعلان‌های تلگرام در بخش «ربات تلگرام» است.', 'Telegram notices are under "Telegram bot".')} />`)}`;
}

/** The settings that live with the newer features; they arrive as text. */
export function FeatureForm({ fields, note, test, after }) {
  const [all, again] = usePoll(() => get('panel/api/features/settings'), 0);
  if (!all) return null;
  const s = { all: Object.fromEntries(Object.entries(all).map(([k, v]) => [k, v === 'true' ? true : v === 'false' ? false : v])), save: async (f) => { await post('panel/api/features/settings', f); ok(T('ذخیره شد', 'Saved')); await again(); } };
  return html`<${SetForm} s=${s} fields=${fields} note=${note} after=${after} />${test && html`<div class="btns" style="margin-top:12px">${test.filter((t) => s.all[t[0]]).map((t) => html`<${Btn} on=${async () => { await post('panel/api/features/notify/' + t[1]); ok(T('فرستاده شد', 'Sent')); }}>${t[2]}<//>`)}</div>`}`;
}
