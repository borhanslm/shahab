// The shop website customers see: plans, ordering, paying, and getting the config.
import { html, render, useState, useEffect, useRef, T, fa, boot, bytes, num, date, GB, Icon, Qr, copy, download, Ltr } from './kit.js';

const KEY = 'orders', DAY = 86400000;
const mine = () => { try { return JSON.parse(localStorage.getItem(KEY)) || []; } catch (e) { return []; } };
const keep = (code) => { try { localStorage.setItem(KEY, JSON.stringify([code, ...mine().filter((x) => x !== code)].slice(0, 20))); } catch (e) { /* private window */ } };
const pretty = (code) => code.replace(/(.{4})(?=.)/g, '$1-');

const talk = (path, doc) => ask(path, new Blob([JSON.stringify(doc)], { type: 'application/json' }));
async function ask(path, body) {
  let msg;
  try { msg = await (await fetch(boot.base + 'shop/' + path, body ? { method: 'POST', body } : {})).json(); } catch (e) { throw new Error(T('اتصال برقرار نشد. دوباره امتحان کن.', 'No connection. Try again.')); }
  if (!msg.success) { if (msg.signIn) boot.who = null; throw Object.assign(new Error(msg.msg), { signIn: msg.signIn }); }
  return msg.obj;
}

function dress(site) {
  const s = document.body.style, [r, g, b] = [1, 3, 5].map((i) => parseInt(site.accent.substr(i, 2), 16));
  s.setProperty('--brand', site.accent); s.setProperty('--on', r * 0.3 + g * 0.59 + b * 0.11 > 140 ? '#17130a' : '#fff');
  // Mixed colours are worked out where they are written, so they have to be written here too.
  document.documentElement.style.setProperty('--brand', site.accent);
  const night = site.tone === 'night' || site.tone !== 'day' && matchMedia('(prefers-color-scheme: dark)').matches;
  document.documentElement.dataset.tone = night ? 'night' : 'day'; document.body.className = fa ? '' : 'en';
  let css = document.getElementById('own'); if (!css) { css = document.createElement('style'); css.id = 'own'; document.head.append(css); } css.textContent = site.css || '';
}

const price = (site, n) => (n ? html`<b>${num(n)}</b> <span>${site.currency}</span>` : html`<b>${T('رایگان', 'Free')}</b>`);
const gb = (n) => +(n / GB).toFixed(1);
const days = (n) => (n ? n + T(' روز', ' days') : T('بدون محدودیت زمان', 'No time limit'));
const devices = (n) => (n ? n + T(' دستگاه هم‌زمان', n > 1 ? ' devices at once' : ' device at once') : T('بدون محدودیت دستگاه', 'Any number of devices'));
const go = (path) => { if (boot.draft) return; if (boot.me) { if (boot.open) location.href = '/' + path; return; } history.pushState(null, '', boot.base + path); dispatchEvent(new PopStateEvent('popstate')); scrollTo(0, 0); };
const Link = ({ to, cls, children }) => html`<a class=${cls} href=${boot.draft ? undefined : boot.base + to} onClick=${(e) => { if (!e.ctrlKey && !e.metaKey) { e.preventDefault(); go(to); } }}>${children}</a>`;

function Busy({ on, cls = '', children, disabled, type = 'button' }) {
  const [busy, set] = useState(false), live = useRef(true); useEffect(() => () => { live.current = false; }, []);
  return html`<button type=${type} class=${'go ' + cls} disabled=${busy || disabled} aria-busy=${busy} onClick=${async () => { if (!on) return; set(true); try { await on(); } finally { if (live.current) set(false); } }}>${busy ? T('صبر کن', 'One moment') : children}</button>`;
}
const signUp = (site) => site.login === 'phone';
const Nav = ({ site }) => html`<div class="wrap nav"><${Link} to="">${site.logo ? html`<img src=${site.logo} alt="" />` : ''}<b>${site.name}</b><//>${boot.open && (signUp(site) ? html`<${Link} to="me" cls="end">${boot.who ? T('پنل کاربری', 'My account') : T('ورود', 'Sign in')}<//>` : html`<${Link} to="track" cls="end">${T('پیگیری سفارش', 'Track an order')}<//>`)}</div>`;

function Window({ title, close, children }) {
  const d = useRef(); useEffect(() => { d.current.showModal(); }, []);
  return html`<dialog ref=${d} onClose=${close} onClick=${(e) => { if (e.target === d.current) d.current.close(); }}><header><h2>${title}</h2><button class="x" aria-label=${T('بستن', 'Close')} onClick=${() => d.current.close()}><${Icon} n="x" /></button></header><div class="body">${children}</div></dialog>`;
}

const ASK = { phone: [T('شمارهٔ موبایل', 'Mobile number'), 'tel'], telegram: [T('آیدی تلگرام', 'Telegram username'), 'text'], any: [T('شمارهٔ موبایل یا آیدی تلگرام', 'Mobile number or Telegram username'), 'text'] };
/** Signing up and in are the same thing: a number, and the code sent to it. */
function SignIn({ done, name: askName }) {
  const [phone, setPhone] = useState(''), [name, setName] = useState(''), [code, setCode] = useState(''), [sent, setSent] = useState(0), [now, tick] = useState(Date.now()), [error, setError] = useState(''), wait = Math.max(0, Math.ceil((sent + 60000 - now) / 1000));
  useEffect(() => { if (!sent) return; const t = setInterval(() => tick(Date.now()), 1000); return () => clearInterval(t); }, [sent]);
  const send = async () => { setError(''); if (boot.draft) return setError(T('این فقط پیش‌نمایش است.', 'This is only a preview.')); try { await talk('code', { phone }); setSent(Date.now()); tick(Date.now()); setCode(''); } catch (e) { setError(e.message); } };
  const check = async (c) => { setError(''); try { boot.who = await talk('login', { phone, code: c, name }); done(); } catch (e) { setError(e.message); setCode(''); } };
  const type = (v) => { v = v.replace(/[۰-۹]/g, (d) => '۰۱۲۳۴۵۶۷۸۹'.indexOf(d)).replace(/\D/g, '').slice(0, 6); setCode(v); };
  return html`<form onSubmit=${(e) => { e.preventDefault(); }}>${!sent ? html`<p class="sumline">${T('شماره‌ات را بنویس تا کد ورود برایت پیامک شود.', 'Write your number and we text you a code.')}</p><label class="f"><span>${T('شمارهٔ موبایل', 'Mobile number')}</span><input class="ltr" type="tel" inputmode="tel" autocomplete="tel" placeholder="0912..." value=${phone} onInput=${(e) => setPhone(e.target.value)} maxlength="20" /></label>${askName && html`<label class="f"><span>${T('اسم (اختیاری)', 'Name (optional)')}</span><input autocomplete="name" value=${name} onInput=${(e) => setName(e.target.value)} maxlength="60" /></label>`}`
    : html`<p class="sumline">${T('کد به ', 'The code went to ')}<bdi dir="ltr">${phone}</bdi>${T(' پیامک شد. ', '. ')}<button type="button" class="plainlink" onClick=${() => { setSent(0); setError(''); }}>${T('شماره را عوض کن', 'Change the number')}</button></p><label class="f"><span>${T('کد پیامک', 'Code')}</span><input class="ltr code" inputmode="numeric" autocomplete="one-time-code" value=${code} onInput=${(e) => type(e.target.value)} ref=${(e) => { if (e && !e.dataset.on) { e.dataset.on = 1; e.focus(); } }} /></label>`}
    ${error && html`<p class="err" role="alert">${error}</p>`}${!sent ? html`<${Busy} type="submit" cls="wide" disabled=${!phone.trim()} on=${send}>${T('کد را بفرست', 'Send the code')}<//>` : html`<${Busy} type="submit" cls="wide" disabled=${code.length < 4} on=${() => check(code)}>${T('ورود', 'Sign in')}<//><button type="button" class="plainlink again" disabled=${wait > 0} onClick=${send}>${wait ? T('ارسال دوباره تا ', 'Send again in ') + wait + T(' ثانیه', ' s') : T('ارسال دوبارهٔ کد', 'Send again')}</button>`}</form>`;
}

function Order({ site, plan, renew, close }) {
  const [, again] = useState(0);
  if (signUp(site) && !boot.who) return html`<${Window} title=${T('ورود یا ثبت‌نام', 'Sign in or sign up')} close=${close}><${SignIn} name=${true} done=${() => again(1)} /><//>`;
  return html`<${Placing} site=${site} plan=${plan} renew=${renew} close=${close} />`;
}
function Placing({ site, plan, renew, close }) {
  const [f, set] = useState({ name: '', contact: '', note: '' }), [error, setError] = useState(''), on = (k) => (e) => set((o) => ({ ...o, [k]: e.target.value })), q = signUp(site) ? null : ASK[site.contact];
  const send = async () => {
    setError(''); if (q && !renew && !f.contact.trim()) return setError(q[0] + T(' را بنویس.', ' is needed.'));
    if (boot.draft) return setError(T('این فقط پیش‌نمایش است.', 'This is only a preview.'));
    try { const o = await ask('order', JSON.stringify({ plan: plan.id, renew, ...f })); if (!signUp(site)) keep(o.code); close(); go('o/' + o.code); } catch (e) { setError(e.message); }
  };
  return html`<${Window} title=${plan.name} close=${close}><p class="sumline">${plan.totalGb ? gb(plan.totalGb) + T(' گیگ', ' GB') : T('حجم نامحدود', 'Unlimited traffic')}، ${days(plan.days)}، ${price(site, plan.price)}</p>
    ${renew ? html`<p>${T('این بسته به همان کانفیگ فعلی‌ات اضافه می‌شود و لینکت عوض نمی‌شود.', 'This is added to the config you have. Your link stays the same.')}</p>` : html`${!signUp(site) && html`<label class="f"><span>${T('اسم (اختیاری)', 'Name (optional)')}</span><input value=${f.name} onInput=${on('name')} autocomplete="name" maxlength="60" /></label>`}${q && html`<label class="f"><span>${q[0]}</span><input class=${fa ? '' : 'ltr'} type=${q[1]} value=${f.contact} onInput=${on('contact')} maxlength="80" /></label>`}<label class="f"><span>${T('توضیح (اختیاری)', 'Note (optional)')}</span><textarea value=${f.note} onInput=${on('note')} maxlength="500"></textarea></label>`}
    ${site.rules && html`<details><summary>${T('قوانین', 'Terms')}</summary><p>${site.rules}</p></details>`}
    ${error && html`<p class="err" role="alert">${error}</p>`}<${Busy} cls="wide" on=${send}>${plan.price ? T('ثبت سفارش و پرداخت', 'Order and pay') : T('ثبت سفارش', 'Order')}<//><//>`;
}

function Plans({ site, plans, pick, label }) {
  if (!plans.length) return html`<div class="none">${T('فعلاً بسته‌ای برای فروش نیست.', 'Nothing is on sale right now.')}</div>`;
  if (site.look === 'row') return html`<div class="rows">${plans.map((p) => html`<div class="row" key=${p.id}><b>${p.name} ${p.badge && html`<i class="badge" style="font-style:normal">${p.badge}</i>`}</b><span class="gb">${p.totalGb ? gb(p.totalGb) + T(' گیگ', ' GB') : T('نامحدود', 'Unlimited')}</span><span>${days(p.days)}</span><span class="price">${price(site, p.price)}</span><button class="go small" onClick=${() => pick(p)}>${label}</button></div>`)}</div>`;
  return html`<div class=${'plans' + (plans.length < 3 ? ' few' : '')}>${plans.map((p) => html`<article class="card" key=${p.id}><h3>${p.name} ${p.badge && html`<span class="badge">${p.badge}</span>`}</h3><div class=${'big' + (p.totalGb ? '' : ' word')}>${p.totalGb ? html`${gb(p.totalGb)}<small>${T('گیگ', 'GB')}</small>` : T('نامحدود', 'Unlimited')}</div><ul><li>${days(p.days)}</li><li>${devices(p.limitIp)}</li>${p.text && html`<li>${p.text}</li>`}</ul><div class="stub"><span class="price">${price(site, p.price)}</span><button class="go small" onClick=${() => pick(p)}>${label}</button></div></article>`)}</div>`;
}

const APPS = [['Android', 'v2rayNG', 'https://github.com/2dust/v2rayNG/releases/latest'], [T('آیفون و آیپد', 'iPhone and iPad'), 'Streisand', 'https://apps.apple.com/app/streisand/id6450534064'], ['Windows', 'v2rayN', 'https://github.com/2dust/v2rayN/releases/latest'], [T('همهٔ دستگاه‌ها', 'Every device'), 'Hiddify', 'https://github.com/hiddify/hiddify-app/releases/latest']];
const Apps = () => html`<div class="apps">${APPS.map(([os, name, url]) => html`<a href=${url} target="_blank" rel="noopener noreferrer"><b>${os}</b><span class="ltr">${name}</span></a>`)}</div>`;
const Talk = ({ site }) => html`<div class="talk">${[[site.telegram, T('تلگرام', 'Telegram')], [site.whatsapp, T('واتساپ', 'WhatsApp')], [site.instagram, T('اینستاگرام', 'Instagram')], [site.phone && 'tel:' + site.phone, site.phone]].filter((x) => x[0]).map(([u, t]) => html`<a class="go small soft" href=${u} target="_blank" rel="noopener noreferrer"><${Ltr}>${t}<//></a>`)}</div>`;
const reachable = (site) => site.telegram || site.whatsapp || site.instagram || site.phone;

const PARTS = {
  plans: ({ site, plans, pick }) => html`<section id="plans"><div class="wrap"><${Plans} site=${site} plans=${plans} pick=${pick} label=${T('سفارش', 'Order')} /></div></section>`,
  how: () => html`<section><div class="wrap"><h2>${T('چطور می‌خرم؟', 'How it works')}</h2><ol class="steps"><li><b>${T('بسته را انتخاب کن', 'Choose a plan')}</b><span>${T('اسم و راه تماست را بنویس.', 'Leave your name and a way to reach you.')}</span></li><li><b>${T('پول را واریز کن', 'Pay')}</b><span>${T('عکس رسید را همان‌جا بفرست.', 'Send a picture of the receipt there.')}</span></li><li><b>${T('کانفیگت را بگیر', 'Get your config')}</b><span>${T('بعد از تأیید، لینک و QR در صفحهٔ سفارشت است.', 'Once approved, the link and QR are on your order page.')}</span></li></ol></div></section>`,
  features: ({ site }) => (site.features || []).length > 0 && html`<section><div class="wrap"><h2>${T('چی می‌گیری', 'What you get')}</h2><div class="feats">${site.features.map((x) => html`<div><b>${x.title}</b><span>${x.text}</span></div>`)}</div></div></section>`,
  apps: () => html`<section><div class="wrap"><h2>${T('برنامهٔ دستگاهت', 'The app for your device')}</h2><${Apps} /></div></section>`,
  faq: ({ site }) => (site.faq || []).length > 0 && html`<section><div class="wrap"><h2>${T('سؤال‌های همیشگی', 'Questions people ask')}</h2>${site.faq.map((x) => html`<details><summary>${x.title}</summary><p>${x.text}</p></details>`)}</div></section>`,
  contact: ({ site }) => reachable(site) && html`<section><div class="wrap"><h2>${T('سؤالی داری؟', 'Any questions?')}</h2><${Talk} site=${site} /></div></section>`,
};

function Front({ site, plans }) {
  useEffect(() => { document.title = site.name; }, [site.name]);
  const [plan, pick] = useState(null), parts = site.sections || [];
  const top = parts[0] === 'plans';
  return html`<div class=${'top' + (site.cover ? ' pic' : '')} style=${site.cover ? { backgroundImage: 'url("' + site.cover + '")' } : ''}><${Nav} site=${site} /><div class="wrap"><h1>${site.title}</h1>${site.intro && html`<p>${site.intro}</p>`}<div class="acts" style=${top ? '' : 'padding-bottom:60px'}><a class="go" href="#plans" onClick=${(e) => { e.preventDefault(); const p = document.getElementById('plans'); if (p) p.scrollIntoView({ block: 'start' }); }}>${site.button || T('دیدن بسته‌ها', 'See the plans')}</a>${site.telegram && html`<a class="go soft" href=${site.telegram} target="_blank" rel="noopener noreferrer">${T('پشتیبانی', 'Support')}</a>`}</div></div></div>
    <main>${parts.map((k, i) => PARTS[k] && html`<div key=${k} style=${k === 'plans' && i ? 'padding-top:150px' : ''}><${PARTS[k]} site=${site} plans=${plans} pick=${pick} /></div>`)}</main><footer><div class="wrap">${site.footer || site.name}</div></footer>
    ${plan && html`<${Order} site=${site} plan=${plan} close=${() => pick(null)} />`}`;
}

/** A receipt photo from a phone is megabytes; what the seller needs of it is not. */
async function shrink(file) {
  const img = new Image(), url = URL.createObjectURL(file);
  try { img.src = url; await img.decode(); } catch (e) { throw new Error(T('این عکس باز نمی‌شود. یک اسکرین‌شات بفرست.', 'That picture cannot be opened. Send a screenshot.')); } finally { setTimeout(() => URL.revokeObjectURL(url), 1000); }
  const k = Math.min(1, 1600 / Math.max(img.width, img.height)), c = document.createElement('canvas'); c.width = Math.round(img.width * k); c.height = Math.round(img.height * k);
  const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, c.width, c.height); g.drawImage(img, 0, 0, c.width, c.height);
  return new Promise((ok) => c.toBlob(ok, 'image/jpeg', 0.82));
}

function Pay({ site, o, done }) {
  const [pic, setPic] = useState(null), [ref, setRef] = useState(''), [error, setError] = useState('');
  const send = async () => { setError(''); if (!pic && !ref.trim()) return setError(T('عکس رسید یا شمارهٔ پیگیری را بفرست.', 'Send the receipt or its number.')); const d = new FormData(); d.append('ref', ref); if (pic) d.append('receipt', pic, 'receipt.jpg'); try { done(await ask('order/' + o.code + '/paid', d)); } catch (e) { setError(e.message); } };
  return html`<div class="panel"><h2>${T('۱. این مبلغ را واریز کن', '1. Pay this amount')}</h2><div class="pay"><span class="no">${num(o.price)} ${site.currency}</span><button class="go small" onClick=${() => copy(String(o.price))}>${T('کپی', 'Copy')}</button></div>
      ${(site.pay || []).map((p) => html`<div class="pay"><span class="no ltr">${/^\d{16}$/.test(p.number.replace(/\D/g, '')) ? p.number.replace(/\D/g, '').replace(/(.{4})(?=.)/g, '$1 ') : p.number}</span><button class="go small" onClick=${() => copy(/^[\d\s-]+$/.test(p.number) ? p.number.replace(/\D/g, '') : p.number)}>${T('کپی', 'Copy')}</button><small>${[p.title, p.holder && T('به نام ', 'In the name of ') + p.holder].filter(Boolean).join(T('، ', ', '))}</small></div>`)}
      ${!(site.pay || []).length && html`<p>${T('برای گرفتن شمارهٔ کارت به پشتیبانی پیام بده.', 'Ask support where to pay.')}</p><${Talk} site=${site} />`}${site.payNote && html`<p>${site.payNote}</p>`}</div>
    <div class="panel"><h2>${T('۲. رسید را بفرست', '2. Send the receipt')}</h2><label class="drop"><input type="file" accept="image/*" onChange=${async (e) => { const f = e.target.files[0]; if (!f) return; setError(''); try { setPic(await shrink(f)); } catch (x) { setError(x.message); } }} />${pic ? html`<img src=${URL.createObjectURL(pic)} alt=${T('رسید', 'Receipt')} /><span>${T('عوض‌کردن عکس', 'Change the picture')}</span>` : html`<b>${T('انتخاب عکس رسید', 'Choose the receipt picture')}</b><span>${T('اسکرین‌شات هم خوب است', 'A screenshot is fine')}</span>`}</label>
      <label class="f"><span>${T('شمارهٔ پیگیری (اگر عکس نداری)', 'Or its reference number')}</span><input class="ltr" value=${ref} onInput=${(e) => setRef(e.target.value)} maxlength="100" /></label>${error && html`<p class="err" role="alert">${error}</p>`}<${Busy} cls="wide" on=${send}>${T('فرستادن رسید', 'Send the receipt')}<//></div>`;
}

const IMPORT = { Android: (s, n) => 'v2rayng://install-config?url=' + encodeURIComponent(s) + '&name=' + encodeURIComponent(n), iPhone: (s) => 'streisand://import/' + encodeURIComponent(s), Hiddify: (s, n) => 'hiddify://import/' + s + '#' + encodeURIComponent(n) };
function Ready({ site, o, plans }) {
  const [renew, setRenew] = useState(false), [plan, pick] = useState(null), a = o.account;
  if (!a) return html`<div class="panel"><p>${T('این کانفیگ دیگر وجود ندارد. به پشتیبانی پیام بده.', 'This config is gone. Ask support.')}</p><${Talk} site=${site} /></div>`;
  const ios = /iPhone|iPad/.test(navigator.userAgent), droid = /Android/.test(navigator.userAgent), left = a.total ? Math.max(0, a.total - a.used) : 0, over = a.expiry > 0 && a.expiry < Date.now() || a.total && !left, name = (l) => { try { if (l.startsWith('vmess://')) return JSON.parse(new TextDecoder().decode(Uint8Array.from(atob(l.slice(8)), (c) => c.charCodeAt(0)))).ps; return decodeURIComponent(l.split('#')[1] || l.split(':')[0]); } catch (e) { return l.split(':')[0]; } };
  return html`<div class="panel"><div class="left"><div><span>${T('حجم باقی‌مانده', 'Traffic left')}</span><b>${a.total ? html`<bdi dir="ltr">${bytes(left)}</bdi>` : T('نامحدود', 'Unlimited')}</b></div><div><span>${T('زمان باقی‌مانده', 'Time left')}</span><b>${!a.expiry ? T('بدون انقضا', 'No expiry') : a.expiry < 0 ? days(Math.round(-a.expiry / DAY)) : days(Math.max(0, Math.ceil((a.expiry - Date.now()) / DAY))) }</b></div></div>${a.total > 0 && html`<div class="bar"><i style=${'width:' + left / a.total * 100 + '%'}></i></div>`}${over ? html`<p class="err">${T('بسته‌ات تمام شده. با تمدید، همین کانفیگ دوباره وصل می‌شود.', 'Your plan has run out. Renew and the same config works again.')}</p>` : a.expiry < 0 && html`<p class="sumline">${T('زمان از اولین اتصال شروع می‌شود.', 'The time starts with your first connection.')}</p>`}</div>
    <div class="panel"><h2>${T('کانفیگ تو', 'Your config')}</h2>${o.sub && html`<${Qr} text=${o.sub} size=${210} /><p class="text">${o.sub}</p>`}<div class="acts">${o.sub && html`<button class="go small" onClick=${() => copy(o.sub)}>${T('کپی لینک', 'Copy the link')}</button>${!ios && html`<a class="go small soft" href=${IMPORT.Android(o.sub, site.name)}>v2rayNG</a>`}${!droid && html`<a class="go small soft" href=${IMPORT.iPhone(o.sub)}>Streisand</a>`}<a class="go small soft" href=${IMPORT.Hiddify(o.sub, site.name)}>Hiddify</a>`}${o.happ && html`<a class="go small soft" href=${o.happ}>Happ</a>`}</div>
      ${o.sub && html`<p>${T('برنامه را نصب کن، بعد روی اسمش بزن یا لینک را کپی کن و داخل برنامه اضافه کن.', 'Install the app, then tap its name here, or copy the link and add it in the app.')}</p>`}
      ${((o.links || []).length > 0 || (o.more || []).length > 0) && html`<details><summary>${T('کانفیگ‌ها تک‌تک', 'The configs one by one')}</summary><ul class="links">${(o.links || []).map((l) => html`<li><span>${name(l)}</span><button class="go small soft" onClick=${() => copy(l)}>${T('کپی', 'Copy')}</button></li>`)}${(o.more || []).map((m) => html`<li><span>${m.name || T('لینک کمکی', 'Mirror')}</span><button class="go small soft" onClick=${() => copy(m.url)}>${T('کپی', 'Copy')}</button></li>`)}</ul></details>`}</div>
    ${(o.files || []).length > 0 && html`<div class="panel"><h2>${T('فایل‌های کانفیگ', 'Config files')}</h2><p class="sumline">${T('فایل را دانلود کن و داخل برنامهٔ همان سرویس باز کن (OpenVPN Connect یا WireGuard).', 'Download the file and open it in its own app (OpenVPN Connect or WireGuard).')}</p><ul class="links">${o.files.map((f) => html`<li><span class="ltr">${f.label}</span><button class="go small" onClick=${() => download(f.name, f.data)}>${T('دانلود', 'Download')}</button></li>`)}</ul></div>`}
    ${(o.logins || []).length > 0 && html`<div class="panel"><h2>${T('نام کاربری و رمز', 'Username and password')}</h2>${o.logins.map((l) => html`<details open=${o.logins.length === 1}><summary><span class="ltr">${l.label}</span></summary><ul class="links">${[[T('سرور', 'Server'), l.host], [T('پورت', 'Port'), l.port], [T('نام کاربری', 'Username'), l.user], [T('رمز', 'Password'), l.password], [T('کلید مشترک (Secret)', 'Shared secret'), l.secret]].filter((x) => x[1]).map(([k, v]) => html`<li><span>${k}: <b class="ltr">${v}</b></span><button class="go small soft" onClick=${() => copy(String(v))}>${T('کپی', 'Copy')}</button></li>`)}</ul></details>`)}</div>`}
    <div class="panel"><h2>${T('برنامه نداری؟', 'Need the app?')}</h2><${Apps} /></div>
    ${!boot.open || !plans.length ? '' : renew ? html`<div style="margin-top:22px"><h2>${T('تمدید با کدام بسته؟', 'Renew with which plan?')}</h2><${Plans} site=${{ ...site, look: 'row' }} plans=${plans} pick=${pick} label=${T('انتخاب', 'Choose')} /></div>` : html`<button class="go wide" onClick=${() => setRenew(true)}>${T('تمدید', 'Renew')}</button>`}${plan && html`<${Order} site=${site} plan=${plan} renew=${o.id || o.code} close=${() => pick(null)} />`}`;
}

const HEAD = { new: T('سفارشت ثبت شد', 'Your order is in'), pending: T('در انتظار تأیید', 'Waiting for approval'), delivering: T('کانفیگت دارد ساخته می‌شود', 'Your config is being made'), done: T('کانفیگت آماده است', 'Your config is ready'), rejected: T('پرداخت تأیید نشد', 'The payment was not confirmed') };
function Status({ site, plans, code }) {
  const [o, set] = useState(null), [error, setError] = useState('');
  const load = async () => { try { const r = await ask('order/' + encodeURIComponent(code)); set(r); if (!signUp(site)) keep(r.code); setError(''); } catch (e) { setError(e.message); } };
  useEffect(() => { set(null); load(); }, [code]);
  const waiting = o && (o.status === 'pending' || o.status === 'delivering');
  useEffect(() => { if (!waiting) return; const t = setInterval(() => { if (!document.hidden) load(); }, 10000); return () => clearInterval(t); }, [waiting, code]);
  useEffect(() => { document.title = (o ? HEAD[o.status] + ' | ' : '') + site.name; }, [o && o.status]);
  return html`<div class="plain"><${Nav} site=${site} /></div><main class="wrap page">${!o ? html`<h1>${error || T('یک لحظه', 'One moment')}</h1>${error && html`<p><${Link} to="track" cls="go">${T('وارد کردن دوبارهٔ کد', 'Enter the code again')}<//></p>`}` : html`<h1>${HEAD[o.status]}</h1><p class="sumline">${o.plan}${o.renew ? T('، تمدید', ', renewal') : ''}، ${date(o.created)}</p>
    ${o.status === 'rejected' && html`<div class="panel"><p>${o.reason || T('رسید با پرداختی که رسیده جور نبود.', 'The receipt did not match a payment.')}</p><p>${T('اگر پرداخت کرده‌ای، رسید درست را دوباره بفرست یا به پشتیبانی پیام بده.', 'If you have paid, send the right receipt again or ask support.')}</p><${Talk} site=${site} /></div>`}
    ${(o.status === 'new' || o.status === 'rejected') && html`<${Pay} site=${site} o=${o} done=${set} />`}${waiting && html`<div class="panel"><div class="wait"><span>${o.price ? T('رسیدت رسید. همین که تأیید شود، کانفیگ همین‌جا می‌آید.', 'We have your receipt. The config appears here once it is approved.') : T('همین که تأیید شود، کانفیگ همین‌جا می‌آید.', 'The config appears here once it is approved.')}</span></div></div>`}
    ${o.status === 'done' && html`<${Ready} site=${site} o=${o} plans=${plans} />`}
    ${boot.who ? html`<${Link} to="me" cls="go soft wide">${T('رفتن به پنل کاربری', 'Go to my account')}<//>` : html`<div class="panel"><h2>${T('کد سفارش', 'Order code')}</h2><div class="codebox"><b class="ltr">${pretty(o.code)}</b><button class="go small soft" onClick=${() => copy(pretty(o.code))}>${T('کپی', 'Copy')}</button></div><p class="sumline">${T('این کد را نگه دار و به کسی نده. با آن هر وقت بخواهی به این صفحه برمی‌گردی.', 'Keep this code to yourself. It brings you back to this page.')}</p></div>`}${waiting && reachable(site) && html`<div class="panel"><h2>${T('طول کشید؟', 'Taking long?')}</h2><${Talk} site=${site} /></div>`}`}</main><footer><div class="wrap">${site.footer || site.name}</div></footer>`;
}

const LEFT = (a) => { const left = a.total ? Math.max(0, a.total - a.used) : 0, over = !a.enable || a.expiry > 0 && a.expiry < Date.now() || a.total > 0 && !left; return { left, over, part: a.total ? left / a.total * 100 : 100 }; };
const timeLeft = (a) => (!a.expiry ? T('بدون انقضا', 'No expiry') : a.expiry < 0 ? days(Math.round(-a.expiry / DAY)) : days(Math.max(0, Math.ceil((a.expiry - Date.now()) / DAY))));

/** A customer's own page: their configs, their orders, and buying more. */
function Account({ site, plans }) {
  const [d, set] = useState(null), [error, setError] = useState(''), [open, setOpen] = useState(null), [renew, setRenew] = useState(null), [buy, setBuy] = useState(null), [form, setForm] = useState(''), [text, setText] = useState(''), [, again] = useState(0);
  const load = async () => { try { set(await ask('me')); setError(''); } catch (e) { if (e.signIn) again((n) => n + 1); else setError(e.message); } };
  useEffect(() => { document.title = T('پنل کاربری', 'My account') + ' | ' + site.name; if (boot.who) load(); }, []);
  if (!boot.who) return html`<div class="plain"><${Nav} site=${site} /></div><main class="wrap page"><h1>${T('ورود یا ثبت‌نام', 'Sign in or sign up')}</h1><div class="panel"><${SignIn} name=${true} done=${() => { again((n) => n + 1); load(); }} /></div></main>`;
  const show = async (c) => { try { setOpen({ ...(await ask('me/config/' + encodeURIComponent(c.id))), id: c.id, title: c.plan || c.email }); } catch (e) { setError(e.message); } };
  const save = async () => { setError(''); try { await talk(form, form === 'add' ? { link: text } : { name: text }); if (form === 'name') boot.who.name = text; setForm(''); setText(''); await load(); } catch (e) { setError(e.message); } };
  const state = { new: T('منتظر پرداخت', 'Not paid'), pending: T('منتظر تأیید', 'Waiting'), delivering: T('در حال تحویل', 'Delivering'), done: T('تحویل شد', 'Delivered'), rejected: T('تأیید نشد', 'Turned down') };
  return html`<div class="plain"><${Nav} site=${site} /></div><main class="wrap page me"><h1>${d && d.name ? T('سلام ', 'Hello ') + d.name : T('پنل کاربری', 'My account')}</h1><p class="sumline"><bdi dir="ltr">${boot.who.phone}</bdi></p>${error && html`<p class="err" role="alert">${error}</p>`}
    ${!d ? html`<p>${T('یک لحظه', 'One moment')}</p>` : html`<h2>${T('کانفیگ‌های من', 'My configs')}</h2>${d.configs.length ? html`<div class="mine">${d.configs.map((c) => { const a = c.account || { total: 0, used: 0, expiry: 0, enable: false }, x = LEFT(a); return html`<article class="panel" key=${c.id}><div class="codebox"><b style="letter-spacing:0">${c.plan || c.email}</b>${x.over && html`<span class="badge bad">${T('تمام شده', 'Run out')}</span>`}</div><div class="left"><div><span>${T('حجم باقی‌مانده', 'Traffic left')}</span><b>${a.total ? html`<bdi dir="ltr">${bytes(x.left)}</bdi>` : T('نامحدود', 'Unlimited')}</b></div><div><span>${T('زمان باقی‌مانده', 'Time left')}</span><b>${timeLeft(a)}</b></div></div><div class="bar"><i style=${'width:' + x.part + '%'}></i></div><div class="acts" style="margin-top:16px"><button class="go small" onClick=${() => show(c)}>${T('اتصال', 'Connect')}</button>${plans.length > 0 && html`<button class="go small soft" onClick=${() => setRenew(c)}>${T('تمدید', 'Renew')}</button>`}</div></article>`; })}</div>` : html`<div class="panel"><p>${T('هنوز کانفیگی نداری. یک بسته بخر تا همین‌جا بیاید.', 'No configs yet. Buy a plan and it shows up here.')}</p></div>`}
      <h2>${T('خرید بستهٔ جدید', 'Buy a new plan')}</h2><${Plans} site=${{ ...site, look: 'row' }} plans=${plans} pick=${setBuy} label=${T('خرید', 'Buy')} />
      ${d.orders.length > 0 && html`<h2>${T('سفارش‌ها', 'Orders')}</h2><div class="panel"><ul class="links">${d.orders.map((o) => html`<li key=${o.code}><span><b>${o.plan}</b>${o.renew ? T(' (تمدید)', ' (renewal)') : ''}<br/><small>${date(o.created)}، ${o.price ? num(o.price) + ' ' + site.currency : T('رایگان', 'Free')}</small></span><${Link} to=${'o/' + o.code} cls="go small soft">${state[o.status]}<//></li>`)}</ul></div>`}
      <h2>${T('حساب', 'Account')}</h2><div class="panel">${form ? html`<label class="f" style="margin-top:0"><span>${form === 'add' ? T('لینک سابسکریپشن کانفیگی که داری', 'The subscription link you have') : T('اسم', 'Name')}</span><input class=${form === 'add' ? 'ltr' : ''} value=${text} onInput=${(e) => setText(e.target.value)} /></label><div class="acts" style="margin-top:14px"><${Busy} cls="small" disabled=${!text.trim()} on=${save}>${T('ذخیره', 'Save')}<//><button class="go small soft" onClick=${() => setForm('')}>${T('انصراف', 'Cancel')}</button></div>` : html`<div class="acts"><button class="go small soft" onClick=${() => { setForm('name'); setText(d.name); }}>${T('تغییر اسم', 'Change name')}</button><button class="go small soft" onClick=${() => { setForm('add'); setText(''); }}>${T('اضافه‌کردن کانفیگ قبلی', 'Add a config I have')}</button><button class="go small soft" onClick=${async () => { try { await talk('logout', {}); } catch (e) { /* gone anyway */ } boot.who = null; go(''); }}>${T('خروج', 'Sign out')}</button></div>`}</div>
      ${reachable(site) && html`<h2>${T('پشتیبانی', 'Support')}</h2><${Talk} site=${site} />`}`}</main><footer><div class="wrap">${site.footer || site.name}</div></footer>
    ${open && html`<${Window} title=${open.title} close=${() => setOpen(null)}><${Ready} site=${site} o=${open} plans=${[]} /><//>`}${renew && html`<${Window} title=${T('تمدید ', 'Renew ') + (renew.plan || renew.email)} close=${() => setRenew(null)}><${Plans} site=${{ ...site, look: 'row' }} plans=${plans} pick=${(p) => { const c = renew; setRenew(null); setBuy({ ...p, renew: c.id }); }} label=${T('انتخاب', 'Choose')} /><//>`}${buy && html`<${Order} site=${site} plan=${buy} renew=${buy.renew} close=${() => setBuy(null)} />`}`;
}

function Track({ site }) {
  useEffect(() => { document.title = T('پیگیری سفارش', 'Track an order') + ' | ' + site.name; }, []);
  const [code, set] = useState(''), old = mine();
  return html`<div class="plain"><${Nav} site=${site} /></div><main class="wrap page"><h1>${T('پیگیری سفارش', 'Track an order')}</h1><form class="panel" onSubmit=${(e) => { e.preventDefault(); const c = code.replace(/[\s-]/g, '').toUpperCase(); if (c) go('o/' + c); }}><label class="f" style="margin-top:0"><span>${T('کد سفارش', 'Order code')}</span><input class="ltr" value=${code} onInput=${(e) => set(e.target.value)} placeholder="XXXX-XXXX-XXXX" autocapitalize="characters" autocomplete="off" /></label><${Busy} type="submit" cls="wide" disabled=${!code.trim()}>${T('نشان بده', 'Show')}<//></form>
    ${old.length > 0 && html`<div class="panel"><h2>${T('سفارش‌های این دستگاه', 'Orders from this device')}</h2><ul class="links">${old.map((c) => html`<li><span class="ltr">${pretty(c)}</span><${Link} to=${'o/' + c} cls="go small soft">${T('باز کن', 'Open')}<//></li>`)}</ul></div>`}</main>`;
}

/** What opening a subscription link in a browser shows. */
function Mine({ site, plans, me }) {
  const talk = me.support && !reachable(site) ? { telegram: me.support } : site;
  useEffect(() => { document.title = (me.title || site.name); }, []);
  return html`<div class="plain"><${Nav} site=${site} /></div><main class="wrap page"><h1>${me.title || T('کانفیگ تو', 'Your config')}</h1>${me.notice && html`<div class="panel"><p>${me.notice}</p></div>`}<${Ready} site=${site} o=${me} plans=${plans} />${reachable(talk) && html`<div class="panel"><h2>${T('پشتیبانی', 'Support')}</h2><${Talk} site=${talk} /></div>`}</main><footer><div class="wrap">${site.footer || site.name}</div></footer>`;
}

function Shop() {
  const [site, setSite] = useState(boot.site), [, move] = useState(0);
  useEffect(() => { const on = () => move((n) => n + 1); addEventListener('popstate', on); return () => removeEventListener('popstate', on); }, []);
  useEffect(() => { if (!boot.draft) return; const on = (e) => { if (e.origin === location.origin && e.data && e.data.site) setSite(e.data.site); }; addEventListener('message', on); parent.postMessage('ready', location.origin); return () => removeEventListener('message', on); }, []);
  dress(site);
  if (boot.me) return html`<${Mine} site=${site} plans=${boot.plans} me=${boot.me} />`;
  const at = boot.draft ? [''] : location.pathname.slice(boot.base.length).split('/');
  return at[0] === 'o' ? html`<${Status} site=${site} plans=${boot.plans} code=${at[1] || ''} />` : at[0] === 'me' ? html`<${Account} site=${site} plans=${boot.plans} />` : at[0] === 'track' ? html`<${Track} site=${site} />` : html`<${Front} site=${site} plans=${boot.plans} />`;
}
render(html`<${Shop} />`, document.getElementById('app'));
