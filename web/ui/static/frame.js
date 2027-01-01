// What surrounds every page: the mark, the menu, the top line, day and night.
import { html, useState, useEffect, T, fa, boot, can, Icon, Btn, get, usePoll, since, bytes } from './kit.js';

export function tone(next) {
  let t = next || localStorage.getItem('tone') || (matchMedia('(prefers-color-scheme: light)').matches ? 'day' : 'night');
  if (next) localStorage.setItem('tone', next);
  document.body.dataset.tone = t;
  if (/^#[0-9a-f]{6}$/i.test(boot.accent || '')) {
    document.body.style.setProperty('--brand', boot.accent);
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(boot.accent.substr(i, 2), 16));
    document.body.style.setProperty('--on-brand', r * 0.3 + g * 0.59 + b * 0.11 > 140 ? '#1a1405' : '#fff');
  }
  return t;
}

export const Mark = () => html`<div class="mark"><svg viewBox="0 0 32 32" aria-hidden="true"><path d="M30 3 12.5 16.2a7.6 7.6 0 1 0 5.4 5.3Z" fill="var(--brand)"/><circle cx="10.6" cy="22" r="3.4" fill="var(--side)"/></svg>${boot.brand}</div>`;

export const MENU = [
  ['', 'dash', T('داشبورد', 'Dashboard'), () => can('accessOverview')],
  ['inbounds', 'inb', T('اینباندها', 'Inbounds'), () => can('accessInbounds') && !(boot.reseller && boot.reseller.isReseller)],
  ['clients', 'usr', T('کاربران', 'Users'), () => can('accessInbounds')],
  ['tunnels', 'tun', T('تانل‌ها', 'Tunnels'), () => can('accessXraySettings')],
  ['nodes', 'srv', T('نودها', 'Nodes'), () => can('accessXraySettings')],
  ['xray', 'rt', T('روتینگ', 'Routing'), () => can('accessXraySettings')],
  ['outbounds', 'out', T('خروجی‌ها', 'Outbounds'), () => can('accessXraySettings')],
  ['store', 'shop', T('فروشگاه', 'Shop'), () => can('accessPanelSettings')],
  ['bot', 'bot', T('ربات تلگرام', 'Telegram bot'), () => can('accessPanelSettings')],
  ['admins', 'usr', T('مدیرها و فروشنده‌ها', 'Admins and resellers'), () => can('superAdmin') || can('manageResellers')],
  ['logs', 'log', T('لاگ‌ها', 'Logs'), () => can('manageOverview')],
  ['settings', 'set', T('تنظیمات', 'Settings'), () => can('accessPanelSettings') || can('accessCoreSettings')],
].filter((m) => m[3]() && !(boot.hidden || '').split(',').map((x) => x.trim()).includes(m[0] || 'index'));

export const go = (path) => { history.pushState(null, '', boot.base + 'panel/' + path); dispatchEvent(new PopStateEvent('popstate')); };
export const here = () => location.pathname.slice((boot.base + 'panel/').length).split('/')[0];

const Link = ({ m, at, n, cls = '' }) => html`<a class=${cls} href=${boot.base + 'panel/' + m[0]} aria-current=${m[0] === at ? 'page' : undefined} onClick=${(e) => { if (!e.ctrlKey && !e.metaKey && !e.shiftKey) { e.preventDefault(); go(m[0]); } }}><${Icon} n=${m[1]} /><span>${m[2]}</span>${n > 0 && html`<i class="count" style="font-style:normal">${n}</i>`}</a>`;

const SMALL = '(max-width: 780px)';
export function Frame({ at, children }) {
  const [t, setT] = useState(document.body.dataset.tone);
  const [small, setSmall] = useState(matchMedia(SMALL).matches);
  const [more, setMore] = useState(false);
  useEffect(() => { const q = matchMedia(SMALL), on = () => setSmall(q.matches); q.addEventListener('change', on); return () => q.removeEventListener('change', on); }, []);
  useEffect(() => setMore(false), [at]);
  const [s] = usePoll(() => (can('accessOverview') ? get('panel/api/server/status', true) : Promise.resolve(null)), 15000);
  const [sold] = usePoll(() => (can('accessPanelSettings') ? get('panel/api/store/totals', true) : Promise.resolve(null)), 20000), n = (sold && sold.pending) || 0;
  const main = ['', 'inbounds', 'clients', 'tunnels'];
  const first = small ? MENU.filter((m) => main.includes(m[0])) : MENU, rest = small ? MENU.filter((m) => !main.includes(m[0])) : [];
  const title = (MENU.find((m) => m[0] === at) || [])[2] || '';
  const up = s && s.xray.state === 'running';
  const signOut = html`<a href=${boot.base + 'logout'}><${Icon} n="exit" /><span>${T('خروج', 'Sign out')}</span></a>`;
  return html`<div class="app">
    <nav class="side" aria-label=${T('منو', 'Menu')}>
      <${Mark} />
      ${first.map((m) => html`<${Link} m=${m} at=${at} n=${m[0] === 'store' ? n : 0} key=${m[0]} />`)}
      ${!small && html`<span style="flex:1"></span>${signOut}`}
      ${small && rest.length > 0 && html`<a class="more" role="button" href="#more" aria-expanded=${more} onClick=${(e) => { e.preventDefault(); setMore(!more); }}><${Icon} n="more" /><span>${T('بیشتر', 'More')}${n > 0 ? ' (' + n + ')' : ''}</span></a>`}
      ${more && html`<div class="sheet">${rest.map((m) => html`<${Link} m=${m} at=${at} n=${m[0] === 'store' ? n : 0} key=${m[0]} />`)}${signOut}</div>`}
    </nav>
    <div>
      <header class="bar">
        <h1>${title}</h1>
        ${s && html`<span class="live" style=${up ? '' : 'color:var(--bad)'}>${up ? T('Xray روشن', 'Xray is on') : T('Xray خاموش', 'Xray is off')}</span>
          <span class="fact wide">${s.publicIP && s.publicIP.ipv4 && s.publicIP.ipv4 !== 'N/A' ? html`<b class="ltr">${s.publicIP.ipv4}</b>` : ''}</span>
          <span class="fact wide">${T('سرور روشن از', 'Server up for')} <b>${since(s.uptime)}</b></span>`}
        <div class="end"><${Btn} icon=${t === 'night' ? 'sun' : 'moon'} label=${t === 'night' ? T('حالت روز', 'Day') : T('حالت شب', 'Night')} on=${() => { setT(tone(t === 'night' ? 'day' : 'night')); }} />
          <${Btn} on=${() => { document.cookie = 'lang=' + (fa ? 'en-US' : 'fa-IR') + '; path=' + boot.base + '; max-age=31536000'; location.reload(); }}>${fa ? 'English' : 'فارسی'}<//></div>
      </header>
      <main class="page">${boot.message && at === '' && html`<div class="msg">${boot.message}</div>`}${children}</main>
    </div>
  </div>`;
}
