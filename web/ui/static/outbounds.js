import { html, useState, useEffect, T, get, post, usePoll, bytes, parse, Btn, Dot, Ltr, Empty, Note, Modal, Field, Input, Select, Json, Area, confirm, ok, toast } from './kit.js';
import { useCore } from './routing.js';

/** A share link as an outbound of the core. */
export function fromLink(link, tag) {
  link = link.trim();
  const stream = (q, net) => {
    const s = { network: net === 'raw' ? 'tcp' : net || 'tcp', security: q.security || 'none' }, host = q.host || '', path = q.path || '/';
    if (s.network === 'ws') s.wsSettings = { path, host }; if (s.network === 'httpupgrade') s.httpupgradeSettings = { path, host }; if (s.network === 'xhttp') s.xhttpSettings = { path, host, mode: q.mode || 'auto' }; if (s.network === 'grpc') s.grpcSettings = { serviceName: q.serviceName || '' };
    if (s.network === 'tcp' && q.headerType === 'http') s.tcpSettings = { header: { type: 'http', request: { path: [path], headers: { Host: [host] } } } };
    if (s.security === 'tls') s.tlsSettings = { serverName: q.sni || host, fingerprint: q.fp || 'chrome', alpn: q.alpn ? q.alpn.split(',') : undefined, allowInsecure: q.allowInsecure === '1' || q.insecure === '1' };
    if (s.security === 'reality') s.realitySettings = { serverName: q.sni, fingerprint: q.fp || 'chrome', publicKey: q.pbk, shortId: q.sid || '', spiderX: q.spx || '' };
    return s;
  };
  const text = (b) => new TextDecoder().decode(Uint8Array.from(atob(b.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0)));
  if (link.startsWith('vmess://')) { const v = JSON.parse(text(link.slice(8))); return { tag, protocol: 'vmess', settings: { vnext: [{ address: v.add, port: Number(v.port), users: [{ id: v.id, security: v.scy || 'auto', alterId: 0 }] }] }, streamSettings: stream({ security: v.tls, host: v.host, path: v.path, sni: v.sni, fp: v.fp, alpn: v.alpn, headerType: v.type, serviceName: v.path }, v.net) }; }
  const scheme = link.split('://')[0], u = new URL(link.replace(/^[a-z0-9]+:/i, 'http:')), q = Object.fromEntries(u.searchParams), address = u.hostname.replace(/^\[|\]$/g, ''), port = Number(u.port || 443), user = decodeURIComponent(u.username);
  if (scheme === 'vless') return { tag, protocol: 'vless', settings: { vnext: [{ address, port, users: [{ id: user, encryption: q.encryption || 'none', flow: q.flow || '' }] }] }, streamSettings: stream(q, q.type) };
  if (scheme === 'trojan') return { tag, protocol: 'trojan', settings: { servers: [{ address, port, password: user }] }, streamSettings: stream({ security: 'tls', ...q }, q.type) };
  if (scheme === 'ss') { const [method, ...pw] = (u.password ? user + ':' + decodeURIComponent(u.password) : text(user)).split(':'); return { tag, protocol: 'shadowsocks', settings: { servers: [{ address, port, method, password: pw.join(':') }] } }; }
  if (/^socks5?$/.test(scheme) || scheme === 'http') return { tag, protocol: scheme === 'http' ? 'http' : 'socks', settings: { servers: [{ address, port, ...(user ? { users: [{ user, pass: decodeURIComponent(u.password) }] } : {}) }] } };
  throw new Error(T('این نوع لینک پشتیبانی نمی‌شود: ', 'This kind of link is not supported: ') + scheme);
}

function OutForm({ row, used, close, done }) {
  const [how, setHow] = useState(row ? 'json' : 'link'), [tag, setTag] = useState(row ? row.tag : ''), [link, setLink] = useState(''), [raw, setRaw] = useState(JSON.stringify(row || { protocol: 'freedom', settings: {} }, null, 2));
  const save = () => {
    try {
      const name = tag.trim(); if (!name) throw new Error(T('یک اسم انگلیسی بده.', 'Give it a name.')); if (used.includes(name) && name !== (row || {}).tag) throw new Error(T('این اسم قبلاً استفاده شده.', 'This name is taken.'));
      return done(how === 'link' ? fromLink(link, name) : { ...JSON.parse(raw), tag: name });
    } catch (e) { toast(e.message, true); }
  };
  return html`<${Modal} title=${row ? T('ویرایش خروجی', 'Edit outbound') : T('خروجی جدید', 'New outbound')} close=${close} foot=${html`<${Btn} kind="main" on=${save}>${T('ذخیره', 'Save')}<//><${Btn} on=${close}>${T('انصراف', 'Cancel')}<//>`}>
    <div class="fields"><${Field} label=${T('اسم', 'Name')} hint=${T('انگلیسی، مثل germany', 'Like germany')}><${Input} ltr v=${tag} set=${setTag} disabled=${!!row} /><//>${!row && html`<${Field} label=${T('از', 'From')}><${Select} v=${how} set=${setHow} options=${[['link', T('لینک کانفیگ', 'A config link')], ['json', 'JSON']]} /><//>`}
      <div class="wide">${how === 'link' ? html`<${Field} label=${T('لینک', 'Link')} hint="vless, vmess, trojan, ss, socks"><${Area} v=${link} set=${setLink} rows=${4} /><//>` : html`<${Json} v=${raw} set=${setRaw} rows=${16} />`}</div></div><//>`;
}

const SSH0 = { tag: '', address: '', port: 22, username: 'root', authType: 'password', password: '', privateKey: '', socksPort: 0, remark: '' };
function SshForm({ row, close, done }) {
  const [f, set] = useState({ ...SSH0, ...row }), on = (k) => (v) => set((o) => ({ ...o, [k]: v }));
  return html`<${Modal} title=${T('خروجی با SSH', 'Outbound over SSH')} close=${close} foot=${html`<${Btn} kind="main" on=${async () => { await post('panel/xray/sshoutbound/save', f); ok(); done(); close(); }}>${T('ذخیره', 'Save')}<//>`}><div class="fields">
    <${Field} label=${T('اسم', 'Name')}><${Input} ltr v=${f.tag} set=${on('tag')} disabled=${!!row} /><//><${Field} label=${T('کاربر', 'User')}><${Input} ltr v=${f.username} set=${on('username')} /><//><${Field} label=${T('آدرس سرور', 'Server')}><${Input} ltr v=${f.address} set=${on('address')} /><//><${Field} label=${T('پورت', 'Port')}><${Input} ltr type="number" v=${f.port} set=${on('port')} /><//>
    <${Field} label=${T('ورود با', 'Sign in with')}><${Select} v=${f.authType} set=${on('authType')} options=${[['password', T('رمز', 'Password')], ['privateKey', T('کلید خصوصی', 'Private key')]]} /><//>
    ${f.authType === 'password' ? html`<${Field} label=${T('رمز', 'Password')}><${Input} ltr type="password" v=${f.password} set=${on('password')} autocomplete="new-password" /><//>` : html`<${Field} wide label=${T('کلید خصوصی', 'Private key')}><${Area} v=${f.privateKey} set=${on('privateKey')} /><//>`}</div><//>`;
}
function VpnForm({ row, close, done }) {
  const [kinds] = usePoll(() => post('panel/xray/vpnoutbound/kinds'), 0), [f, set] = useState({ tag: '', kind: 'wireguard', remark: '', enable: true, ...row, settings: JSON.stringify((row || {}).settings || {}, null, 2) }), on = (k) => (v) => set((o) => ({ ...o, [k]: v }));
  return html`<${Modal} title=${T('خروجی با VPN دیگر', 'Outbound over another VPN')} close=${close} foot=${html`<${Btn} kind="main" disabled=${parse(f.settings, null) === null} on=${async () => { await post('panel/xray/vpnoutbound/save', f); ok(); done(); close(); }}>${T('ذخیره', 'Save')}<//>`}><div class="fields">
    <${Field} label=${T('اسم', 'Name')}><${Input} ltr v=${f.tag} set=${on('tag')} disabled=${!!row} /><//><${Field} label=${T('نوع', 'Kind')}><${Select} v=${f.kind} set=${on('kind')} options=${(kinds || []).map((k) => [k.kind, k.kind + (k.available ? '' : ' (' + k.why + ')')])} /><//><div class="wide"><${Json} v=${f.settings} set=${on('settings')} rows=${14} /></div></div><//>`;
}

function Warp({ cfg, save, close }) {
  const [port, setPort] = useState(40000), [s, again] = usePoll(() => post('panel/xray/warpsocks/state', {}, true), 1500), [have] = usePoll(() => post('panel/xray/warpsocks/installed', {}, true), 0);
  const add = () => save({ ...cfg, outbounds: [...cfg.outbounds.filter((o) => o.tag !== 'warp'), { tag: 'warp', protocol: 'socks', settings: { servers: [{ address: '127.0.0.1', port: Number(port) }] } }] }, T('خروجی warp اضافه شد', 'The warp outbound was added')).then(close);
  const done = (have && have.installed) || (s && s.done && s.success && s.action !== 'uninstall');
  return html`<${Modal} title="Cloudflare WARP" close=${close} foot=${html`${done && html`<${Btn} kind="main" on=${add}>${T('اضافه‌کردن به خروجی‌ها', 'Add to the outbounds')}<//>`}<${Btn} kind=${done ? '' : 'main'} disabled=${s && s.running} on=${async () => { await post('panel/xray/warpsocks/install', { port }); await again(); }}>${done ? T('نصب دوباره', 'Install again') : T('نصب', 'Install')}<//>${done && html`<${Btn} kind="red" disabled=${s && s.running} on=${async () => { await post('panel/xray/warpsocks/uninstall'); await again(); }}>${T('حذف', 'Uninstall')}<//>`}`}>
    <${Note}>${T('با WARP سایت‌ها آی‌پی کلودفلر را می‌بینند. برای باز شدن سایت‌هایی که آی‌پی سرور را بسته‌اند مفید است.', "With WARP, sites see a Cloudflare address. Useful for sites that block the server's own.")}<//><div style="max-width:160px;margin:14px 0"><${Field} label=${T('پورت داخلی', 'Inner port')}><${Input} ltr type="number" v=${port} set=${setPort} /><//></div>${s && s.log && html`<pre style="max-height:240px">${s.log}</pre>`}<//>`;
}

export function Outbounds() {
  const { cfg, error, save } = useCore(), [dialog, setDialog] = useState(null), [result, setResult] = useState({});
  const [traffic, retraffic] = usePoll(() => get('panel/xray/getOutboundsTraffic', true), 10000), [ssh, ressh] = usePoll(() => post('panel/xray/sshoutbound/list', {}, true), 0), [vpn, revpn] = usePoll(() => post('panel/xray/vpnoutbound/list', {}, true), 0);
  if (!cfg) return html`<${Empty}>${error || '...'}<//>`;
  const outs = cfg.outbounds || [], close = () => setDialog(null), use = (tag) => (traffic || []).find((t) => t.tag === tag) || {};
  const where = (o) => { const s = o.settings || {}, x = (s.vnext || s.servers || [])[0] || (s.peers ? { address: s.peers[0].endpoint } : {}); return x.address ? x.address + (x.port ? ':' + x.port : '') : ''; };
  const test = async (o) => { setResult((r) => ({ ...r, [o.tag]: '...' })); try { const r = await post('panel/xray/testOutbound', { outbound: JSON.stringify(o), allOutbounds: JSON.stringify(outs) }, true); setResult((x) => ({ ...x, [o.tag]: r.success ? r.delay + ' ms' + (r.exit && r.exit.ip ? ', ' + r.exit.ip : '') : T('نشد: ', 'Failed: ') + r.error })); } catch (e) { setResult((x) => ({ ...x, [o.tag]: e.message })); } };
  const put = (next, text) => save({ ...cfg, outbounds: next }, text);
  const inUse = (tag) => ((cfg.routing || {}).rules || []).some((r) => r.outboundTag === tag);
  return html`<div class="grid"><div class="box c12"><div class="hd"><h2>${T('اولی، خروجی همه است مگر قانونی چیز دیگری بگوید', 'The first is for everything no rule speaks of')}</h2><div class="end"><${Btn} on=${() => setDialog(['warp'])}>WARP<//><${Btn} kind="main" icon="plus" on=${() => setDialog(['out'])}>${T('خروجی جدید', 'New outbound')}<//></div></div>
      <div class="scroll"><table class="t"><thead><tr><th>${T('اسم', 'Name')}</th><th>${T('نوع', 'Kind')}</th><th>${T('آدرس', 'Address')}</th><th>${T('ترافیک', 'Traffic')}</th><th>${T('تست', 'Test')}</th><th></th></tr></thead><tbody>${outs.map((o, i) => html`<tr key=${o.tag}><td class="nm ltr">${o.tag}</td><td>${{ freedom: T('مستقیم', 'Direct'), blackhole: T('بسته', 'Blocked') }[o.protocol] || o.protocol}</td><td class="ltr">${where(o)}</td><td class="ltr">${bytes((use(o.tag).up || 0) + (use(o.tag).down || 0))}</td><td class="ltr" title=${result[o.tag]} style="max-width:220px;overflow:hidden;text-overflow:ellipsis">${result[o.tag] || ''}</td>
        <td class="acts-cell"><div class="acts">${o.protocol !== 'blackhole' && html`<${Btn} on=${() => test(o)}>${T('تست', 'Test')}<//>`}<${Btn} icon="up" label=${T('بالاتر', 'Up')} disabled=${!i} on=${() => { const n = [...outs], [x] = n.splice(i, 1); n.splice(i - 1, 0, x); return put(n); }} /><${Btn} icon="edit" label=${T('ویرایش', 'Edit')} on=${() => setDialog(['out', o, i])} /><${Btn} icon="del" kind="red" label=${T('حذف', 'Delete')} disabled=${outs.length < 2} on=${async () => { if (await confirm(inUse(o.tag) ? T(`«${o.tag}» در قانون‌های روتینگ استفاده شده و آن قانون‌ها هم پاک می‌شوند.`, `"${o.tag}" is used by routing rules; those go too.`) : T(`«${o.tag}» پاک شود؟`, `Delete "${o.tag}"?`), T('پاک کن', 'Delete'))) await save({ ...cfg, outbounds: outs.filter((_, j) => j !== i), routing: { ...cfg.routing, rules: ((cfg.routing || {}).rules || []).filter((r) => r.outboundTag !== o.tag) } }); }} /></div></td></tr>`)}</tbody></table></div></div>
    <div class="box c12"><div class="hd"><h2>${T('خروجی با SSH یا VPN دیگر', 'Outbounds over SSH or another VPN')}</h2><div class="end"><${Btn} icon="plus" on=${() => setDialog(['ssh'])}>SSH<//><${Btn} icon="plus" on=${() => setDialog(['vpn'])}>VPN<//></div></div>
      ${(ssh || []).length + (vpn || []).length ? html`<div class="list">${[...(ssh || []).map((x) => ['ssh', x]), ...(vpn || []).map((x) => ['vpn', x])].map(([k, x]) => html`<div class="item" key=${k + x.tag}><${Ltr} cls="nm">${x.tag}<//><span class="tag">${k === 'ssh' ? 'SSH' : x.kind}</span><${Ltr}>${x.address || x.iface || ''}<//><span class="end"><${Btn} on=${async () => { const s = await post(`panel/xray/${k}outbound/status`, { tag: x.tag }); (s.running ? ok : (t) => toast(t, true))(s.running ? T('وصل است', 'Connected') : (s.log || T('قطع است', 'Not connected')).slice(-300)); }}>${T('وضعیت', 'State')}<//><${Btn} icon="edit" label=${T('ویرایش', 'Edit')} on=${() => setDialog([k, x])} /><${Btn} icon="del" kind="red" label=${T('حذف', 'Delete')} on=${async () => { if (await confirm(T(`«${x.tag}» پاک شود؟`, `Delete "${x.tag}"?`), T('پاک کن', 'Delete'))) { await post(`panel/xray/${k}outbound/delete`, { tag: x.tag }); ressh(); revpn(); } }} /></span></div>`)}</div>` : html`<${Note}>${T('ترافیک را از یک سرور یا VPN دیگر بیرون می‌برد؛ بعد در روتینگ با همین اسم استفاده می‌شود.', 'Sends traffic out through another server or VPN; routing then uses it by its name.')}<//>`}</div></div>
    ${dialog && dialog[0] === 'out' && html`<${OutForm} row=${dialog[1]} used=${outs.map((o) => o.tag)} close=${close} done=${async (n) => { const next = [...outs]; if (dialog[1]) next[dialog[2]] = n; else next.push(n); await put(next); close(); }} />`}${dialog && dialog[0] === 'warp' && html`<${Warp} cfg=${cfg} save=${save} close=${close} />`}
    ${dialog && dialog[0] === 'ssh' && html`<${SshForm} row=${dialog[1]} close=${close} done=${ressh} />`}${dialog && dialog[0] === 'vpn' && html`<${VpnForm} row=${dialog[1]} close=${close} done=${revpn} />`}`;
}
