import { html, useState, useEffect, T, get, post, usePoll, Btn, Ltr, Empty, Note, Modal, Field, Input, Select, Check, Json, Tabs, confirm, ok, toast } from './kit.js';

/** The core's configuration, read once and written whole. */
export function useCore() {
  const [cfg, set] = useState(null), [tags, setTags] = useState([]), [url, setUrl] = useState(''), [error, setError] = useState('');
  const load = async () => { try { const r = JSON.parse(await post('panel/xray/', {}, true)); set(r.xraySetting); setTags(r.inboundTags || []); setUrl(r.outboundTestUrl); } catch (e) { setError(e.message); } };
  useEffect(() => { load(); }, []);
  const save = async (next, text) => { await post('panel/xray/update', { xraySetting: JSON.stringify(next, null, 2), outboundTestUrl: url }); set(next); ok(text || T('ذخیره شد و تا چند ثانیه دیگر اعمال می‌شود', 'Saved; in effect within seconds')); };
  return { cfg, tags, url, error, save, load };
}

const words = (v) => (Array.isArray(v) ? v : v ? [v] : []);
const split = (v) => v.split(/[\s,،]+/).filter(Boolean);
const READY = [
  ['ads', T('بستن تبلیغات', 'Block ads'), { domain: ['geosite:category-ads-all'], outboundTag: 'blocked' }],
  ['bt', T('بستن تورنت', 'Block torrents'), { protocol: ['bittorrent'], outboundTag: 'blocked' }],
  ['private', T('بستن شبکهٔ داخلی سرور', "Block the server's own network"), { ip: ['geoip:private'], outboundTag: 'blocked' }],
  ['ir', T('بستن سایت‌های ایرانی از سرور خارج', 'Block Iranian sites'), { domain: ['regexp:.*\\.ir$'], outboundTag: 'blocked' }, { ip: ['geoip:ir'], outboundTag: 'blocked' }],
];
const same = (a, b) => ['domain', 'ip', 'protocol'].every((k) => JSON.stringify(words(a[k])) === JSON.stringify(words(b[k]))) && a.outboundTag === b.outboundTag && !a.user && !a.inboundTag;

function RuleForm({ rule, cfg, tags, close, done }) {
  const r = rule || {}, [f, set] = useState({ domain: words(r.domain).join('\n'), ip: words(r.ip).join('\n'), user: words(r.user).join('\n'), inboundTag: words(r.inboundTag), port: r.port || '', network: r.network || '', to: r.balancerTag ? 'b:' + r.balancerTag : r.outboundTag || 'direct' });
  const on = (k) => (v) => set((o) => ({ ...o, [k]: v }));
  const outs = [...(cfg.outbounds || []).map((o) => [o.tag, o.tag]), ...((cfg.routing || {}).balancers || []).map((b) => ['b:' + b.tag, b.tag + T(' (متعادل‌کننده)', ' (balancer)')])];
  const save = () => {
    const { domain, ip, user, inboundTag, port, network, outboundTag, balancerTag, ...rest } = r, n = { type: 'field', ...rest };
    for (const k of ['domain', 'ip', 'user']) { const v = split(f[k]); if (v.length) n[k] = k === 'domain' ? v.map((x) => (/^[a-z]+:/.test(x) ? x : 'domain:' + x)) : v; }
    if (f.inboundTag.length) n.inboundTag = f.inboundTag; if (f.port) n.port = String(f.port); if (f.network) n.network = f.network;
    if (f.to.startsWith('b:')) n.balancerTag = f.to.slice(2); else n.outboundTag = f.to;
    if (!n.domain && !n.ip && !n.user && !n.inboundTag && !n.port && !n.network && !n.protocol) return toast(T('حداقل یک شرط بنویس.', 'Give at least one condition.'), true);
    return done(n);
  };
  return html`<${Modal} title=${rule ? T('ویرایش قانون', 'Edit rule') : T('قانون جدید', 'New rule')} close=${close} foot=${html`<${Btn} kind="main" on=${save}>${T('ذخیره', 'Save')}<//><${Btn} on=${close}>${T('انصراف', 'Cancel')}<//>`}>
    <div class="fields"><${Field} label=${T('سایت‌ها', 'Sites')} hint=${T('هر کدام در یک خط، مثل google.com یا geosite:telegram', 'One per line, like google.com or geosite:telegram')}><textarea class="in ltr" rows="4" value=${f.domain} onInput=${(e) => on('domain')(e.target.value)}></textarea><//>
      <${Field} label=${T('آی‌پی‌ها', 'Addresses')} hint=${T('مثل 1.1.1.0/24 یا geoip:us', 'Like 1.1.1.0/24 or geoip:us')}><textarea class="in ltr" rows="4" value=${f.ip} onInput=${(e) => on('ip')(e.target.value)}></textarea><//>
      <${Field} label=${T('کاربرها', 'Users')} hint=${T('خالی یعنی همه', 'Empty means everybody')}><textarea class="in ltr" rows="3" value=${f.user} onInput=${(e) => on('user')(e.target.value)}></textarea><//>
      <div>${tags.length > 0 && html`<span style="font-weight:600">${T('فقط از این اینباندها', 'Only from these inbounds')}</span><div style="max-height:120px;overflow:auto">${tags.map((t) => html`<${Check} key=${t} on=${f.inboundTag.includes(t)} set=${(v) => on('inboundTag')(v ? [...f.inboundTag, t] : f.inboundTag.filter((x) => x !== t))}><${Ltr}>${t}<//><//>`)}</div>`}</div>
      <${Field} label=${T('پورت مقصد', 'Target port')}><${Input} ltr v=${f.port} set=${on('port')} placeholder="53,443,1000-2000" /><//><${Field} label=${T('شبکه', 'Network')}><${Select} v=${f.network} set=${on('network')} options=${[['', T('هر دو', 'Both')], ['tcp', 'TCP'], ['udp', 'UDP']]} /><//>
      <${Field} wide label=${T('برود به', 'Goes to')}><${Select} v=${f.to} set=${on('to')} options=${outs} /><//></div><//>`;
}

export function Routing() {
  const { cfg, tags, error, save } = useCore(), [tab, setTab] = useState('rules'), [dialog, setDialog] = useState(null), [raw, setRaw] = useState('');
  if (!cfg) return html`<${Empty}>${error || '...'}<//>`;
  const routing = cfg.routing || {}, rules = routing.rules || [], dns = cfg.dns || {}, log = cfg.log || {};
  const put = (next, text) => save({ ...cfg, routing: { ...routing, rules: next } }, text);
  const move = (i, d) => { const n = [...rules], [x] = n.splice(i, 1); n.splice(i + d, 0, x); return put(n); };
  const first = Math.max(0, rules.findIndex((r) => r.outboundTag === 'api') + 1); // the panel's own rule stays on top
  const blocked = (cfg.outbounds || []).some((o) => o.tag === 'blocked');
  const what = (r) => [...words(r.domain), ...words(r.ip), ...words(r.protocol)].slice(0, 4).join(', ') + ([...words(r.domain), ...words(r.ip)].length > 4 ? ' ...' : '');
  let broken = false; try { JSON.parse(raw || '{}'); } catch (e) { broken = true; }
  return html`<div class="box"><${Tabs} v=${tab} set=${(t) => { setTab(t); if (t === 'raw') setRaw(JSON.stringify(cfg, null, 2)); }} tabs=${[['rules', T('قانون‌ها', 'Rules')], ['dns', 'DNS'], ['raw', T('کل تنظیم (JSON)', 'Whole config (JSON)')]]} />
    ${tab === 'rules' && html`<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));margin-bottom:14px">${READY.map(([k, text, ...rs]) => { const on = rs.every((x) => rules.some((r) => same(r, x))); return html`<${Check} key=${k} on=${on} set=${(v) => put(v ? [...rules.slice(0, first), ...rs.filter((x) => !rules.some((r) => same(r, x))).map((x) => ({ type: 'field', ...x })), ...rules.slice(first)] : rules.filter((r) => !rs.some((x) => same(r, x)))).catch(() => {})}>${text}<//>`; })}
        <${Check} on=${log.access && log.access !== 'none'} set=${(v) => save({ ...cfg, log: { ...log, access: v ? './access.log' : 'none' } }).catch(() => {})}>${T('ثبت اتصال‌ها در لاگ', 'Record connections in the log')}<//></div>
      ${!blocked && html`<div class="warn">${T('خروجی blocked وجود ندارد، پس قانون‌های بستن کار نمی‌کنند. از بخش خروجی‌ها اضافه‌اش کن.', 'There is no outbound named blocked, so the blocking rules do nothing. Add one under Outbounds.')}</div>`}
      <div class="hd"><h2>${T('به ترتیب از بالا بررسی می‌شوند', 'Checked from the top down')}</h2><${Btn} kind="main end" icon="plus" on=${() => setDialog([-1, null])}>${T('قانون جدید', 'New rule')}<//></div>
      <div class="scroll"><table class="t"><thead><tr><th>${T('مقصد', 'Target')}</th><th>${T('از', 'From')}</th><th>${T('برود به', 'Goes to')}</th><th></th></tr></thead><tbody>${rules.map((r, i) => html`<tr key=${i}><td class="ltr" style="white-space:normal">${what(r) || [r.port && T('پورت ', 'port ') + r.port, r.network].filter(Boolean).join(' ') || T('همه', 'Anything')}</td><td class="ltr" style="white-space:normal">${[...words(r.user), ...words(r.inboundTag)].slice(0, 3).join(', ') || T('همه', 'Everybody')}</td><td class="nm ltr">${r.outboundTag || r.balancerTag}</td>
        <td class="acts-cell">${r.outboundTag === 'api' ? html`<span class="note">${T('برای خود پنل', 'For the panel')}</span>` : html`<div class="acts"><${Btn} icon="up" label=${T('بالاتر', 'Up')} disabled=${i <= first} on=${() => move(i, -1)} /><${Btn} icon="down" label=${T('پایین‌تر', 'Down')} disabled=${i === rules.length - 1} on=${() => move(i, 1)} /><${Btn} icon="edit" label=${T('ویرایش', 'Edit')} on=${() => setDialog([i, r])} /><${Btn} icon="del" kind="red" label=${T('حذف', 'Delete')} on=${async () => { if (await confirm(T('این قانون پاک شود؟', 'Delete this rule?'), T('پاک کن', 'Delete'))) await put(rules.filter((_, j) => j !== i)); }} /></div>`}</td></tr>`)}</tbody></table></div>`}
    ${tab === 'dns' && html`<${Dns} dns=${dns} save=${(d) => save({ ...cfg, dns: d })} />`}
    ${tab === 'raw' && html`<p class="note" style="margin-bottom:10px">${T('اینباندهای ساخته‌شده در پنل اینجا نیستند و خودکار اضافه می‌شوند.', 'Inbounds made in the panel are not in here; they are added by themselves.')}</p><${Json} v=${raw} set=${setRaw} rows=${26} />
      <div class="btns" style="margin-top:12px"><${Btn} kind="main" disabled=${broken} on=${() => save(JSON.parse(raw))}>${T('ذخیره', 'Save')}<//><${Btn} on=${async () => { if (await confirm(T('قانون‌ها و خروجی‌های فعلی با حالت اول عوض شوند؟', 'Replace your rules and outbounds with the original ones?'), T('برگردان', 'Restore'))) { const d = await get('panel/xray/getDefaultJsonConfig'); await save(d); setRaw(JSON.stringify(d, null, 2)); } }}>${T('برگشت به حالت اول', 'Back to the original')}<//></div>`}</div>
    ${dialog && html`<${RuleForm} rule=${dialog[1]} cfg=${cfg} tags=${tags} close=${() => setDialog(null)} done=${async (n) => { const next = [...rules]; if (dialog[0] < 0) next.splice(first, 0, n); else next[dialog[0]] = n; await put(next); setDialog(null); }} />`}`;
}

function Dns({ dns, save }) {
  const [v, set] = useState((dns.servers || []).map((s) => (typeof s === 'string' ? s : JSON.stringify(s))).join('\n')), [q, setQ] = useState(dns.queryStrategy || 'UseIP');
  const go = () => { const servers = v.split('\n').map((x) => x.trim()).filter(Boolean).map((x) => (x.startsWith('{') ? JSON.parse(x) : x)); return save(servers.length ? { ...dns, servers, queryStrategy: q } : undefined); };
  return html`<div class="form"><${Field} label=${T('سرورهای DNS', 'DNS servers')} hint=${T('هر کدام در یک خط، مثل 1.1.1.1 یا https://dns.google/dns-query. خالی یعنی DNS خود سرور.', "One per line, like 1.1.1.1 or https://dns.google/dns-query. Empty uses the server's own.")}><textarea class="in ltr" rows="5" value=${v} onInput=${(e) => set(e.target.value)}></textarea><//>
    <${Field} label=${T('نوع آی‌پی', 'Address type')}><${Select} v=${q} set=${setQ} options=${[['UseIP', 'IPv4 + IPv6'], ['UseIPv4', 'IPv4'], ['UseIPv6', 'IPv6']]} /><//><div><${Btn} kind="main" on=${async () => { try { await go(); } catch (e) { if (e instanceof SyntaxError) toast(e.message, true); } }}>${T('ذخیره', 'Save')}<//></div></div>`;
}
