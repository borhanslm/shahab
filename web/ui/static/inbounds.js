import { html, useState, useMemo, T, boot, can, get, post, postJSON, usePoll, bytes, GB, num, parse, random, Btn, Switch, Dot, Ltr, Proto, protoName, Empty, Note, Modal, Field, Input, Select, Check, Json, Tabs, Menu, Meter, confirm, ok, copy, download } from './kit.js';
import { UserRow, UserForm, LinksModal, left } from './users.js';

/** A port that the router in front of this server does not let in. */
const shut = (port) => { const open = (boot.openPorts || '').split(/[\s,،]+/).filter(Boolean); return open.length > 0 && !open.some((r) => { const [a, b = a] = r.split('-').map(Number); return port >= a && port <= b; }); };

/** What a config travels in, as the short tags of the table. */
export function carries(r) {
  const s = parse(r.streamSettings, {}) || {}, out = [];
  const net = { tcp: 'TCP', raw: 'TCP', ws: 'WS', grpc: 'gRPC', xhttp: 'XHTTP', httpupgrade: 'HTTPUpgrade', kcp: 'mKCP', hysteria: 'QUIC', tuic: 'QUIC', naive: 'H2' }[s.network];
  if (net && /^(vless|vmess|trojan|shadowsocks|hysteria2?|tuic|anytls|naive)$/.test(r.protocol)) out.push(net);
  if (s.security === 'reality') out.push('REALITY'); else if (s.security === 'tls' && !/^(hysteria2?|tuic|naive|anytls)$/.test(r.protocol)) out.push('TLS');
  return out;
}

const SEND = ['remark', 'enable', 'listen', 'port', 'protocol', 'expiryTime', 'total', 'settings', 'streamSettings', 'sniffing', 'trafficReset', 'trafficResetDay', 'shareAddrStrategy', 'shareAddr', 'subSortIndex', 'excludeFromSub', 'disableFlow', 'preserveClientTraffic', 'tunnelRouteId', 'tunnelRoutePort', 'up', 'down', 'allTime',
  'trafficMultiplierEnable', 'trafficMultiplierAfter', 'trafficMultiplier', 'speedLimitEnable', 'speedLimitSeparate', 'speedLimitDown', 'speedLimitUp', 'speedLimitAfter'];
export const saveInbound = (r) => post('panel/api/inbounds/update/' + r.id, Object.fromEntries(SEND.filter((k) => r[k] !== undefined).map((k) => [k, r[k]])));

// ---- making ----------------------------------------------------------------

/** Every kind worth having in Iran, at once. */
export function MakeAll({ close, done }) {
  const [d] = usePoll(() => get('panel/api/links/all'), 0);
  const [link, setLink] = useState(null), [off, setOff] = useState([]), [prefix, setPrefix] = useState(''), [made, setMade] = useState(null);
  if (!d) return null;
  const chosen = link === null ? ((d.links.find((l) => l.enable) || d.links[0] || {}).id || 0) : Number(link);
  const make = async () => { setMade(await postJSON('panel/api/links/configs', { linkId: chosen, kinds: d.kinds.map((k) => k.id).filter((k) => !off.includes(k)), prefix })); done(); };
  if (made) return html`<${Modal} title=${T('کانفیگ‌ها', 'Configs')} close=${close} foot=${html`<${Btn} kind="main" on=${close}>${T('باشه', 'OK')}<//>`}>
    <div class="list">${made.map((m) => html`<div class="item"><${Dot} on=${!m.error} bad=${m.error} /><b>${m.name}</b><span class="end">${m.error ? html`<span class="note bad">${m.error}</span>` : html`<${Ltr}>${m.port}<//>`}</span></div>`)}</div><//>`;
  return html`<${Modal} title=${T('ساخت همهٔ کانفیگ‌ها', 'Make all configs')} close=${close} foot=${html`<${Btn} kind="main" icon="zap" disabled=${off.length === d.kinds.length} on=${make}>${T('بساز', 'Make')}<//><${Btn} on=${close}>${T('انصراف', 'Cancel')}<//>`}>
    <div class="fields"><${Field} label=${T('برای تانل', 'For tunnel')} hint=${T('آدرس سرور ایران خودکار داخل همه می‌آید.', 'The Iran address goes into all of them.')}><${Select} v=${chosen} set=${setLink} options=${[...d.links.map((l) => [l.id, l.name]), [0, T('بدون تانل، مستقیم به همین سرور', 'No tunnel, straight to this server')]]} /><//>
    <${Field} label=${T('اسم اول کانفیگ‌ها', 'Name before each')} hint=${T('اختیاری', 'Optional')}><${Input} v=${prefix} set=${setPrefix} maxlength="30" /><//></div>
    <div class="kinds">${d.kinds.map((k) => html`<label><input type="checkbox" checked=${!off.includes(k.id)} onChange=${(e) => setOff(e.target.checked ? off.filter((x) => x !== k.id) : [...off, k.id])} />${k.name}<span class="ltr">${k.udp ? 'UDP' : 'TCP'}</span></label>`)}</div><//>`;
}

function MakeOne({ close, done }) {
  const [list] = usePoll(() => get('panel/api/inbounds/presets'), 0);
  const [f, set] = useState({ preset: 'VLESS + REALITY', remark: '', port: '', sni: '' });
  const on = (k) => (v) => set((o) => ({ ...o, [k]: v }));
  const make = async () => { await post('panel/api/inbounds/addPreset', f); ok(T('ساخته شد', 'Made')); done(); close(); };
  if (!list) return null;
  return html`<${Modal} title=${T('اینباند جدید', 'New inbound')} close=${close} foot=${html`<${Btn} kind="main" on=${make}>${T('بساز', 'Make')}<//><${Btn} on=${close}>${T('انصراف', 'Cancel')}<//>`}>
    <div class="fields"><${Field} wide label=${T('مدل', 'Kind')}><${Select} v=${f.preset} set=${on('preset')} options=${list.map((p) => p.name)} /><//>
      <${Field} label=${T('اسم', 'Name')}><${Input} v=${f.remark} set=${on('remark')} /><//>
      <${Field} label=${T('پورت', 'Port')} hint=${T('خالی یعنی خودش انتخاب کند', 'Empty picks a free one')}><${Input} ltr type="number" min="1" max="65535" v=${f.port} set=${on('port')} /><//>
      ${/REALITY|TLS/.test(f.preset) && html`<${Field} wide label="SNI" hint=${T('اختیاری. سایتی که کانفیگ شبیه آن دیده می‌شود.', 'Optional. The site the config looks like.')}><${Input} ltr v=${f.sni} set=${on('sni')} placeholder="www.microsoft.com" /><//>`}</div>
    <p class="note" style="margin-top:14px">${T('بقیهٔ تنظیم‌ها با بهترین مقدار پر می‌شوند و بعداً از «ویرایش» عوض می‌شوند.', 'Everything else gets its best value and can be changed later under Edit.')}</p><//>`;
}

// ---- editing ---------------------------------------------------------------

const XRAY = /^(vless|vmess|trojan|shadowsocks|hysteria2?|tuic|anytls|naive)$/;
const NETS = [['tcp', 'TCP'], ['xhttp', 'XHTTP'], ['ws', 'WebSocket'], ['grpc', 'gRPC'], ['httpupgrade', 'HTTPUpgrade'], ['kcp', 'mKCP']];

/** The transport and its cover, as fields. Whatever it has no field for is kept. */
function Stream({ s, set, proto }) {
  const own = /^(hysteria2?|tuic|naive|anytls)$/.test(proto), put = (k, v) => set({ ...s, [k]: v }), sub = (k, patch) => put(k, { ...(s[k] || {}), ...patch });
  const key = { ws: 'wsSettings', xhttp: 'xhttpSettings', httpupgrade: 'httpupgradeSettings' }[s.network], t = s.tlsSettings || {}, r = s.realitySettings || {};
  const [certs] = usePoll(() => post('panel/setting/defaultSettings', {}, true), 0);
  const cert = (t.certificates || [])[0] || {};
  const keys = async () => { const k = await get('panel/api/server/getNewX25519Cert'); sub('realitySettings', { privateKey: k.privateKey, settings: { ...(r.settings || {}), publicKey: k.publicKey } }); ok(T('کلید تازه ساخته شد؛ کاربرها باید کانفیگ را دوباره بگیرند.', 'New keys; users must fetch the config again.')); };
  return html`<div class="fields">
    ${!own && html`<${Field} label=${T('انتقال', 'Transport')}><${Select} v=${s.network === 'raw' ? 'tcp' : s.network} set=${(v) => set({ ...s, network: v, ...(v === 'grpc' && !s.grpcSettings ? { grpcSettings: { serviceName: random(8), multiMode: false } } : {}), ...(['ws', 'xhttp', 'httpupgrade'].includes(v) ? { [v + 'Settings']: s[v + 'Settings'] || { path: '/' + random(8), host: '', ...(v === 'xhttp' ? { mode: 'auto' } : {}) } } : {}) })} options=${NETS} /><//>`}
    <${Field} label=${T('پوشش', 'Cover')}><${Select} v=${s.security || 'none'} disabled=${own} set=${(v) => set({ ...s, security: v, ...(v === 'tls' && !s.tlsSettings ? { tlsSettings: { serverName: '', alpn: ['h2', 'http/1.1'], certificates: [{ certificateFile: '', keyFile: '' }], settings: { fingerprint: 'chrome' } } } : {}) })} options=${[['none', T('ندارد', 'None')], ['tls', 'TLS'], ['reality', 'REALITY']]} /><//>
    ${key && html`<${Field} label=${T('مسیر', 'Path')}><${Input} ltr v=${(s[key] || {}).path} set=${(v) => sub(key, { path: v })} /><//><${Field} label="Host"><${Input} ltr v=${(s[key] || {}).host} set=${(v) => sub(key, { host: v })} /><//>`}
    ${s.network === 'grpc' && html`<${Field} label="Service name"><${Input} ltr v=${(s.grpcSettings || {}).serviceName} set=${(v) => sub('grpcSettings', { serviceName: v })} /><//>`}
    ${s.security === 'reality' && html`<${Field} label=${T('سایت پوششی', 'Covered site')} hint=${T('با پورت، مثل www.microsoft.com:443', 'With its port, like www.microsoft.com:443')}><${Input} ltr v=${r.target || r.dest} set=${(v) => sub('realitySettings', { target: v, dest: v })} /><//>
      <${Field} label="SNI" hint=${T('چند تا را با ویرگول جدا کن', 'Separate several with commas')}><${Input} ltr v=${(r.serverNames || []).join(',')} set=${(v) => sub('realitySettings', { serverNames: v.split(',').map((x) => x.trim()).filter(Boolean) })} /><//>
      <${Field} label=${T('کلید عمومی', 'Public key')}><${Input} ltr v=${(r.settings || {}).publicKey} set=${(v) => sub('realitySettings', { settings: { ...(r.settings || {}), publicKey: v } })} /><//>
      <${Field} label="Short ID"><${Input} ltr v=${(r.shortIds || []).join(',')} set=${(v) => sub('realitySettings', { shortIds: v.split(',').map((x) => x.trim()) })} /><//>
      <div class="wide"><${Btn} icon="reset" on=${keys}>${T('ساخت کلید تازه', 'New keys')}<//></div>`}
    ${s.security === 'tls' && html`<${Field} label=${T('دامنه (SNI)', 'Domain (SNI)')}><${Input} ltr v=${t.serverName} set=${(v) => sub('tlsSettings', { serverName: v })} /><//>
      <${Field} label="ALPN"><${Input} ltr v=${(t.alpn || []).join(',')} set=${(v) => sub('tlsSettings', { alpn: v.split(',').map((x) => x.trim()).filter(Boolean) })} /><//>
      <${Field} label=${T('فایل گواهی', 'Certificate file')} hint=${cert.certificate && !cert.certificateFile ? T('الان گواهی خودساختهٔ پنل داخلش است.', 'It holds a certificate the panel made itself.') : ''}><${Input} ltr v=${cert.certificateFile} set=${(v) => sub('tlsSettings', { certificates: [{ ...cert, certificateFile: v, ...(v ? { certificate: undefined } : {}) }] })} /><//>
      <${Field} label=${T('فایل کلید', 'Key file')}><${Input} ltr v=${cert.keyFile} set=${(v) => sub('tlsSettings', { certificates: [{ ...cert, keyFile: v, ...(v ? { key: undefined } : {}) }] })} /><//>
      ${certs && certs.defaultCert && html`<div class="wide"><${Btn} on=${() => sub('tlsSettings', { certificates: [{ certificateFile: certs.defaultCert, keyFile: certs.defaultKey }], settings: { ...(t.settings || {}), allowInsecure: false } })}>${T('گواهی خود پنل را بگذار', "Use the panel's certificate")}<//></div>`}
      <div class="wide"><${Check} on=${(t.settings || {}).allowInsecure} set=${(v) => sub('tlsSettings', { settings: { ...(t.settings || {}), allowInsecure: v } })} hint=${T('برای گواهی خودساخته لازم است.', 'Needed with a certificate nobody else signed.')}>${T('کاربر گواهی را بدون بررسی قبول کند', "Users' programs accept it unchecked")}<//></div>`}
  </div>`;
}

export function EditInbound({ row, close, done }) {
  const [r, set] = useState({ ...row }), [tab, setTab] = useState('main');
  const [raw, setRaw] = useState(null);
  const on = (k) => (v) => set((o) => ({ ...o, [k]: v }));
  const settings = parse(r.settings, {}), stream = parse(r.streamSettings, {}), xray = XRAY.test(r.protocol);
  const openRaw = (t) => { setTab(t); if (t === 'json') { const { clients, ...rest } = parse(r.settings, {}); setRaw({ settings: JSON.stringify(rest, null, 2), streamSettings: JSON.stringify(parse(r.streamSettings, {}), null, 2), sniffing: JSON.stringify(parse(r.sniffing, {}), null, 2) }); } };
  const keep = (k) => (v) => { setRaw({ ...raw, [k]: v }); const doc = parse(v, null); if (!doc) return; set({ ...r, [k]: JSON.stringify(k === 'settings' && settings.clients ? { ...doc, clients: settings.clients } : doc, null, 2) }); };
  const broken = raw && tab === 'json' && ['settings', 'streamSettings', 'sniffing'].some((k) => parse(raw[k] || '{}', null) === null);
  const save = async () => { await saveInbound(r); ok(T('ذخیره شد', 'Saved')); done(); close(); };
  const sniff = parse(r.sniffing, {}) || {};
  return html`<${Modal} wide title=${T('ویرایش ', 'Edit ') + (r.remark || r.port)} close=${close} foot=${html`<${Btn} kind="main" disabled=${broken} on=${save}>${T('ذخیره', 'Save')}<//><${Btn} on=${close}>${T('انصراف', 'Cancel')}<//>`}>
    <${Tabs} v=${tab} set=${openRaw} tabs=${[['main', T('اصلی', 'Main')], xray && ['stream', T('انتقال و پوشش', 'Transport and cover')], ['limits', T('محدودیت و اشتراک', 'Limits and sharing')], ['json', 'JSON']]} />
    ${tab === 'main' && html`<div class="fields"><${Field} label=${T('اسم', 'Name')}><${Input} v=${r.remark} set=${on('remark')} /><//>
      <${Field} label=${T('پورت', 'Port')} hint=${T('اگر عوض شود، کاربرها باید سابسکریپشن را به‌روز کنند.', 'If it changes, users must update their subscription.')}><${Input} ltr type="number" min="1" max="65535" v=${r.port} set=${on('port')} /><//>
      <${Field} label=${T('پروتکل', 'Protocol')}><${Input} v=${protoName(r.protocol)} set=${() => {}} disabled /><//>
      <${Field} label=${T('گوش‌دادن روی آی‌پی', 'Listen on')} hint=${T('خالی یعنی همه', 'Empty means all')}><${Input} ltr v=${r.listen} set=${on('listen')} /><//>
      ${r.protocol === 'shadowsocks' && html`<${Field} label=${T('رمزنگاری', 'Cipher')}><${Input} ltr v=${settings.method} set=${() => {}} disabled /><//>`}
      <div class="wide"><${Check} on=${sniff.enabled} set=${(v) => set({ ...r, sniffing: JSON.stringify({ destOverride: ['http', 'tls', 'quic'], ...sniff, enabled: v }) })} hint=${T('برای مسدودکردن سایت و روتینگ با دامنه لازم است.', 'Needed to block sites and to route by domain.')}>${T('تشخیص سایت مقصد (Sniffing)', 'Detect the site (sniffing)')}<//></div></div>`}
    ${tab === 'stream' && html`<${Stream} s=${stream} proto=${r.protocol} set=${(v) => set({ ...r, streamSettings: JSON.stringify(v, null, 2) })} />`}
    ${tab === 'limits' && html`<div class="fields"><${Field} label=${T('سقف حجم کل اینباند (گیگ)', 'Traffic cap of the inbound (GB)')} hint=${T('۰ یعنی نامحدود', '0 is unlimited')}><${Input} ltr type="number" min="0" v=${r.total ? +(r.total / GB).toFixed(2) : 0} set=${(v) => on('total')(Math.round((v || 0) * GB))} /><//>
      <${Field} label=${T('صفرشدن ترافیک', 'Reset traffic')}><${Select} v=${r.trafficReset || 'never'} set=${on('trafficReset')} options=${[['never', T('هیچ‌وقت', 'Never')], ['hourly', T('هر ساعت', 'Hourly')], ['daily', T('هر روز', 'Daily')], ['weekly', T('هر هفته', 'Weekly')], ['monthly', T('هر ماه', 'Monthly')]]} /><//>
      <div class="wide"><${Check} on=${r.speedLimitEnable} set=${on('speedLimitEnable')}>${T('محدودیت سرعت هر کاربر', 'Limit the speed of each user')}<//></div>
      ${r.speedLimitEnable && html`<${Field} label=${T('سرعت (مگابیت)', 'Speed (Mbps)')}><${Input} ltr type="number" min="0" v=${+((r.speedLimitDown || 0) * 8 / 1000).toFixed(1)} set=${(v) => on('speedLimitDown')(Math.round((v || 0) * 1000 / 8))} /><//><${Field} label=${T('بعد از این حجم (گیگ)', 'After this much (GB)')} hint=${T('۰ یعنی از اول', '0 is from the start')}><${Input} ltr type="number" min="0" v=${+((r.speedLimitAfter || 0) / GB).toFixed(2)} set=${(v) => on('speedLimitAfter')(Math.round((v || 0) * GB))} /><//>`}
      <${Field} label=${T('آدرس داخل کانفیگ', 'Address in the config')}><${Select} v=${r.shareAddrStrategy || 'node'} set=${on('shareAddrStrategy')} options=${[['node', T('خودکار (تانل یا همین سرور)', 'Automatic (tunnel or this server)')], ['custom', T('آدرس دلخواه', 'My own')]]} /><//>
      ${r.shareAddrStrategy === 'custom' && html`<${Field} label=${T('آی‌پی یا دامنه', 'IP or domain')}><${Input} ltr v=${r.shareAddr} set=${on('shareAddr')} placeholder="ir.example.com" /><//>`}
      <div class="wide"><${Check} on=${r.excludeFromSub} set=${on('excludeFromSub')}>${T('در سابسکریپشن نیاید', 'Leave out of subscriptions')}<//></div></div>`}
    ${tab === 'json' && raw && html`<p class="note" style="margin-bottom:12px">${T('برای تنظیم‌هایی که در فرم نیستند. کاربرها اینجا نیستند و دست نمی‌خورند.', 'For settings the form does not have. Users are not in here and are left alone.')}</p>
      <h3>settings</h3><${Json} v=${raw.settings} set=${keep('settings')} rows=${10} />${xray && html`<h3>streamSettings</h3><${Json} v=${raw.streamSettings} set=${keep('streamSettings')} rows=${14} />`}<h3>sniffing</h3><${Json} v=${raw.sniffing} set=${keep('sniffing')} rows=${5} />`}
  <//>`;
}

// ---- the page --------------------------------------------------------------

export function Inbounds() {
  const [list, again, error] = usePoll(() => get('panel/api/inbounds/list', true), 10000);
  const [online] = usePoll(() => post('panel/api/inbounds/onlines', {}, true), 5000);
  const [q, setQ] = useState(''), [open, setOpen] = useState(0), [dialog, setDialog] = useState(null);
  const on = useMemo(() => new Set(online || []), [online]);
  const shown = (list || []).filter((r) => !q || [r.remark, r.protocol, protoName(r.protocol), r.port, ...carries(r)].join(' ').toLowerCase().includes(q.toLowerCase()));
  const sum = (list || []).reduce((a, r) => ({ up: a.up + r.up, down: a.down + r.down }), { up: 0, down: 0 });
  const people = new Set((list || []).flatMap((r) => (r.clientStats || []).map((c) => c.email)));
  const close = () => setDialog(null), may = can('editInbound');
  const flip = async (r, v) => { await saveInbound({ ...r, enable: v }); ok((r.remark || r.port) + (v ? T(' روشن شد', ' is on') : T(' خاموش شد', ' is off'))); again(); };
  const remove = async (r) => { if (!await confirm(T(`اینباند «${r.remark || r.port}» پاک شود؟ این کانفیگ برای همهٔ کاربرهایش از کار می‌افتد.`, `Delete "${r.remark || r.port}"? It stops working for all its users.`), T('پاک کن', 'Delete'))) return; await post('panel/api/inbounds/del/' + r.id); ok(T('پاک شد', 'Deleted')); again(); };
  return html`
    <div class="sum"><span>${T('اینباند', 'Inbounds')}<b>${num((list || []).length)}</b></span><span>${T('کاربر', 'Users')}<b>${num(people.size)}</b></span><span>${T('آنلاین', 'Online')}<b>${num(on.size)}</b></span><span>${T('آپلود', 'Up')}<b class="ltr">${bytes(sum.up)}</b></span><span>${T('دانلود', 'Down')}<b class="ltr">${bytes(sum.down)}</b></span></div>
    <div class="box"><div class="hd"><input class="in" type="search" placeholder=${T('جست‌وجوی اسم، پروتکل یا پورت', 'Search name, protocol or port')} aria-label=${T('جست‌وجو', 'Search')} value=${q} onInput=${(e) => setQ(e.target.value)} />
      ${can('createInbound') && html`<div class="end">${can('accessXraySettings') && html`<${Btn} kind="main" icon="zap" on=${() => setDialog(['all'])}>${T('ساخت همهٔ کانفیگ‌ها', 'Make all configs')}<//>`}<${Btn} icon="plus" on=${() => setDialog(['one'])}>${T('اینباند جدید', 'New inbound')}<//><${Menu} items=${[[T('صفرکردن ترافیک همه', 'Reset all traffic'), async () => { if (await confirm(T('ترافیک همهٔ اینباندها صفر شود؟', 'Reset the traffic of every inbound?'), T('صفر کن', 'Reset'))) { await post('panel/api/inbounds/resetAllTraffics'); ok(); again(); } }], [T('خروجی همه (JSON)', 'Export all (JSON)'), () => download('inbounds.json', JSON.stringify(list, null, 2), 'application/json')], [T('وارد کردن از JSON', 'Import from JSON'), () => setDialog(['import'])]]} /></div>`}</div>
      ${error && !list && html`<${Empty}>${error}<//>`}
      ${list && !shown.length && html`<${Empty}>${q ? T('چیزی با این اسم پیدا نشد.', 'Nothing matches.') : T('هنوز کانفیگی نداری. با «ساخت همهٔ کانفیگ‌ها» در چند ثانیه شروع کن.', 'No configs yet. "Make all configs" gets you started.')}<//>`}
      ${shown.length > 0 && html`<div class="scroll"><table class="t"><thead><tr><th></th><th>${T('اسم', 'Name')}</th><th>${T('پروتکل', 'Protocol')}</th><th>${T('پورت', 'Port')}</th><th>${T('کاربر', 'Users')}</th><th>${T('آنلاین', 'Online')}</th><th>${T('ترافیک', 'Traffic')}</th><th></th></tr></thead><tbody>
        ${shown.map((r) => { const c = r.clientStats || [], n = c.filter((x) => on.has(x.email)).length, isOpen = open === r.id; return html`
          <tr key=${r.id} class=${r.enable ? '' : 'off'}><td class="keep"><${Switch} on=${r.enable} disabled=${!may} set=${(v) => flip(r, v).catch(() => again())} label=${T('روشن یا خاموش: ', 'On or off: ') + (r.remark || r.port)} /></td><td class="nm">${r.remark || protoName(r.protocol)}</td>
            <td><${Proto} p=${r.protocol} />${carries(r).map((x) => html`<span class="tag">${x}</span>`)}</td><td class="ltr">${r.port}${shut(r.port) && html` <span class="tag" style="background:var(--bad);color:#fff" title=${T('این پورت در فهرست پورت‌های باز سرور نیست؛ روی روتر بازش کن و به فهرست اضافه‌اش کن.', 'Not among the open ports of this server: open it on the router and add it to the list.')}>${T('بسته', 'closed')}</span>`}</td><td>${c.length}</td><td><${Dot} on=${n} />${n}</td><td class="ltr">${bytes(r.up + r.down)}${r.total ? ' / ' + bytes(r.total) : ''}</td>
            <td class="keep acts-cell"><div class="acts">${may && html`<${Btn} icon="edit" label=${T('ویرایش', 'Edit')} on=${async () => setDialog(['edit', await get('panel/api/inbounds/get/' + r.id)])} />`}
              <${Menu} items=${[may && [T('صفرکردن ترافیک', 'Reset traffic'), async () => { await saveInbound({ ...r, up: 0, down: 0 }); ok(); again(); }], can('deleteClient') && [T('حذف کاربرهای تمام‌شده', 'Delete users who ran out'), async () => { if (await confirm(T('کاربرهایی که حجم یا زمانشان تمام شده پاک شوند؟', 'Delete the users who ran out?'), T('پاک کن', 'Delete'))) { await post('panel/api/inbounds/delDepletedClients/' + r.id); ok(); again(); } }], [T('کپی JSON', 'Copy JSON'), async () => copy(JSON.stringify(await get('panel/api/inbounds/get/' + r.id), null, 2))], can('deleteInbound') && [T('پاک‌کردن', 'Delete'), () => remove(r), true]]} />
              <${Btn} icon=${isOpen ? 'up' : 'down'} label=${T('کاربرهایش', 'Its users')} aria-expanded=${isOpen} on=${() => setOpen(isOpen ? 0 : r.id)} /></div></td></tr>
          ${isOpen && html`<tr class="sub" key=${r.id + 'u'}><td colspan="8">${c.length ? html`<table class="t"><tbody>${c.map((x) => html`<tr key=${x.email} class=${x.enable ? '' : 'off'}><td class="keep"><${Dot} on=${on.has(x.email)} /><${Ltr} cls="nm">${x.email}<//></td><td><${Meter} used=${x.up + x.down} total=${x.total} /></td><td class="ltr">${bytes(x.up + x.down)} / ${x.total ? bytes(x.total) : '∞'}</td><td>${left(x.expiryTime)}</td><td class="keep acts-cell"><div class="acts"><${Btn} icon="qr" label=${T('لینک و QR', 'Link and QR')} on=${() => setDialog(['links', x.email])} /></div></td></tr>`)}</tbody></table>` : html`<${Empty}>${T('این اینباند کاربری ندارد.', 'This inbound has no users.')}<//>`}</td></tr>`}`; })}</tbody></table></div>`}</div>
    ${dialog && dialog[0] === 'all' && html`<${MakeAll} close=${close} done=${again} />`}${dialog && dialog[0] === 'one' && html`<${MakeOne} close=${close} done=${again} />`}
    ${dialog && dialog[0] === 'edit' && html`<${EditInbound} row=${dialog[1]} close=${close} done=${again} />`}${dialog && dialog[0] === 'links' && html`<${LinksModal} email=${dialog[1]} close=${close} />`}
    ${dialog && dialog[0] === 'import' && html`<${ImportJson} close=${close} done=${again} />`}`;
}

function ImportJson({ close, done }) {
  const [v, set] = useState('');
  const run = async () => { const doc = parse(v, null), rows = Array.isArray(doc) ? doc : doc ? [doc] : []; let n = 0; for (const r of rows) { await post('panel/api/inbounds/import', { data: JSON.stringify(r) }); n++; } ok(n + T(' اینباند وارد شد', ' inbounds imported')); done(); close(); };
  return html`<${Modal} wide title=${T('وارد کردن از JSON', 'Import from JSON')} close=${close} foot=${html`<${Btn} kind="main" disabled=${!parse(v, null)} on=${run}>${T('وارد کن', 'Import')}<//>`}><${Json} v=${v} set=${set} rows=${16} /><//>`;
}
