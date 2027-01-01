import { html, useState, useEffect, useRef, T, can, get, post, usePoll, bytes, mbps, num, since, Btn, Dot, Ltr, Proto, Empty, Note, confirm, ok, Switch } from './kit.js';
import { go } from './frame.js';
import { carries } from './inbounds.js';

const Ring = ({ name, v, note }) => html`<div class="meter"><svg viewBox="0 0 120 84" role="img" aria-label=${name + ' ' + Math.round(v) + '%'}>
  <path d="M14 74a46 46 0 1 1 92 0" fill="none" stroke="var(--track)" stroke-width="11" stroke-linecap="round" pathLength="100"/>
  <path d="M14 74a46 46 0 1 1 92 0" fill="none" stroke=${v > 85 ? 'var(--bad)' : v > 70 ? 'var(--brand)' : 'var(--ok)'} stroke-width="11" stroke-linecap="round" pathLength="100" stroke-dasharray=${Math.max(0.1, v) + ' 200'}/>
  <text x="60" y="70" direction="ltr">${Math.round(v)}%</text></svg><b>${name}</b><span>${note}</span></div>`;

const KEEP = 60;
function Speed({ s }) {
  const [, draw] = useState(0);
  const mem = useRef({ down: [], up: [] }).current;
  useEffect(() => { if (!s) return; for (const k of ['down', 'up']) { mem[k].push((s.netIO[k] || 0) * 8 / 1e6); if (mem[k].length > KEEP) mem[k].shift(); } draw((n) => n + 1); }, [s]);
  // Round ceilings, so the scale does not breathe with every sample.
  const peak = Math.max(1, ...mem.down, ...mem.up), step = 10 ** Math.floor(Math.log10(peak)), top = Math.ceil(peak / step * 2) / 2 * step;
  const at = (v, i, n) => `${((KEEP - n + i) / (KEEP - 1) * 756 + 44).toFixed(1)} ${(150 - v / top * 138).toFixed(1)}`;
  const line = (a) => a.length > 1 ? 'M ' + a.map((v, i) => at(v, i, a.length)).join(' L ') : '';
  const first = mem.down.length ? at(0, 0, mem.down.length).split(' ')[0] : 44;
  return html`<div class="box c8"><div class="hd"><h2>${T('سرعت شبکه', 'Network speed')}</h2><div class="speeds end">
      <span class="speed d"><span>${T('دانلود', 'Down')}</span><b class="ltr">${s ? mbps(s.netIO.down) : '0'}</b><${Ltr}>Mbps<//></span>
      <span class="speed u"><span>${T('آپلود', 'Up')}</span><b class="ltr">${s ? mbps(s.netIO.up) : '0'}</b><${Ltr}>Mbps<//></span></div></div>
    <svg id="net" viewBox="0 0 800 170" preserveAspectRatio="none" role="img" aria-label=${T('سرعت دو دقیقهٔ اخیر', 'Speed of the last two minutes')}>
      ${[0, 0.5, 1].map((f) => html`<path class="g" d=${'M44 ' + (150 - f * 138) + 'H800'} vector-effect="non-scaling-stroke"/>`)}
      <path d=${line(mem.down) ? line(mem.down) + ` L 800 150 L ${first} 150 Z` : ''} fill="var(--down)" opacity=".16"/>
      <path d=${line(mem.down)} fill="none" stroke="var(--down)" stroke-width="2.500" vector-effect="non-scaling-stroke"/><path d=${line(mem.up)} fill="none" stroke="var(--up)" stroke-width="2.500" vector-effect="non-scaling-stroke"/></svg>
    <div class="scale ltr"><span>${+top.toFixed(1)}</span><span>${+(top / 2).toFixed(2)}</span><span>0</span></div></div>`;
}

function Xray({ s, again }) {
  const state = s && s.xray.state;
  const act = async (path, text) => { await post('panel/api/server/' + path); ok(text); await again(); };
  return html`<div class="box c4"><div class="hd"><h2>${T('هستهٔ Xray', 'Xray core')}</h2>${s && html`<span class="live end" style=${state === 'running' ? '' : 'color:var(--bad)'}>${state === 'running' ? T('در حال اجرا', 'Running') : state === 'stop' ? T('متوقف', 'Stopped') : T('خطا', 'Error')}</span>`}</div>
    <dl class="kv"><dt>${T('نسخه', 'Version')}</dt><dd class="ltr">${s ? s.xray.version : '...'}</dd><dt>${T('اتصال‌های باز', 'Open connections')}</dt><dd>${s ? num(s.tcpCount + s.udpCount) : '...'}</dd><dt>${T('پنل روشن از', 'Panel up for')}</dt><dd>${s ? since(s.appUptime || (s.appStats && s.appStats.uptime) || 0) : '...'}</dd></dl>
    ${s && s.xray.errorMsg && state !== 'running' && html`<code class="code">${s.xray.errorMsg}</code>`}
    ${can('accessXraySettings') && html`<div class="btns"><${Btn} on=${() => act('restartXrayService', T('Xray ری‌استارت شد', 'Xray restarted'))}>${state === 'running' ? T('ری‌استارت', 'Restart') : T('روشن کن', 'Start')}<//>
      ${state === 'running' && html`<${Btn} kind="red" on=${async () => { if (await confirm(T('همهٔ کاربرها تا روشن‌کردن دوباره قطع می‌شوند.', 'All users are cut off until you start it again.'), T('متوقف کن', 'Stop it'))) await act('stopXrayService', T('Xray متوقف شد', 'Xray stopped')); }}>${T('توقف', 'Stop')}<//>`}
      ${can('manageOverview') && html`<${Btn} on=${() => go('logs')}>${T('لاگ', 'Log')}<//>`}</div>`}</div>`;
}

const METHOD = { gre: 'GRE', greudp: 'GRE/UDP', ipip: 'IPIP', sit: 'SIT' };
export function methodName(id, methods) {
  const m = (methods || []).find((x) => x.id === id); if (!m) return id;
  const engine = m.engine === 'shahab' ? T('شهاب', 'Shahab') + (m.kind === 'quic' ? ' QUIC' : m.kind === 'plain' ? T(' بدون رمز', ' plain') : '') : m.engine === 'frp' ? 'FRP' : '';
  return [METHOD[m.carrier], engine].filter(Boolean).join(' + ') + (m.carrier ? '' : m.reverse ? T('، معکوس', ', reverse') : T('، مستقیم', ', direct'));
}

function Tunnel() {
  const [d] = usePoll(() => get('panel/api/links/all', true), 15000);
  if (!d) return html`<div class="box c4"><div class="hd"><h2>${T('تانل', 'Tunnel')}</h2></div></div>`;
  const l = d.links.find((x) => x.enable) || d.links[0];
  if (!l) return html`<div class="box c4"><div class="hd"><h2>${T('تانل', 'Tunnel')}</h2></div><${Note}>${T('هنوز تانلی بین ایران و خارج نداری.', 'There is no tunnel between Iran and abroad yet.')}<//><div class="btns" style="margin-top:14px"><${Btn} kind="main" on=${() => go('tunnels')}>${T('ساخت تانل', 'Make a tunnel')}<//></div></div>`;
  const name = (id) => (d.servers.find((s) => s.id === id) || {}).name, up = l.state && l.state.up, paths = l.state && l.state.engine ? l.state.engine.paths : [];
  return html`<div class="box c4"><div class="hd"><h2>${T('تانل', 'Tunnel')}</h2><span class="live end" style=${up ? '' : 'color:' + (l.enable ? 'var(--bad)' : 'var(--dim)')}>${up ? T('وصل', 'Connected') : !l.enable ? T('خاموش', 'Off') : l.state ? T('قطع', 'Down') : T('در حال بررسی', 'Checking')}</span></div>
    <div class="tun"><span class="end-pt">${T('ایران', 'Iran')}<small>${name(l.entryId)}</small></span><span class="wire">${up && html`<i></i>`}</span><span class="end-pt">${T('خارج', 'Abroad')}<small>${name(l.exitId)}</small></span></div>
    <table class="ways"><tbody>${paths.length ? paths.slice(0, 4).map((p) => html`<tr><td><${Dot} on=${p.up} bad=${!p.up} />${p.name === l.state.method ? html`<b>${methodName(p.name, d.methods)}</b>` : methodName(p.name, d.methods)}</td><td>${p.up ? html`<${Ltr}>${Math.round(p.rttMs)} ms<//>` : T('قطع', 'Down')}</td></tr>`) : html`<tr><td>${methodName(l.state && l.state.method, d.methods) || ''}</td><td></td></tr>`}</tbody></table>
    <div class="btns" style="margin-top:12px"><${Btn} on=${() => go('tunnels')}>${T('مدیریت تانل', 'Manage')}<//></div></div>`;
}

export function Dashboard() {
  const [s, again] = usePoll(() => get('panel/api/server/status', true), 2000);
  const mayList = can('accessInbounds');
  const [list, relist] = usePoll(() => (mayList ? get('panel/api/inbounds/list', true) : Promise.resolve([])), 15000);
  const [rates] = usePoll(() => (mayList ? post('panel/api/inbounds/clientRates', {}, true) : Promise.resolve({})), 5000);
  const [online] = usePoll(() => (mayList ? post('panel/api/inbounds/onlines', {}, true) : Promise.resolve([])), 5000);
  const pct = (x) => (x && x.total ? x.current / x.total * 100 : 0), of = (x) => html`<${Ltr}>${bytes(x.current, 1)} / ${bytes(x.total, 1)}<//>`;
  const on = (online || []).map((e) => [e, (rates || {})[e] || {}]).map(([e, r]) => [e, (r.upBps || 0) + (r.downBps || 0)]).sort((a, b) => b[1] - a[1]);
  const set = new Set(online || []);
  return html`<div class="grid">
    <div class="box c8"><div class="hd"><h2>${T('وضعیت سرور', 'Server')}</h2>${s && html`<span class="note end ltr">${[s.osName, s.osVersion].filter(Boolean).join(' ')}</span>`}</div>
      <div class="meters">${s ? html`<${Ring} name="CPU" v=${s.cpu} note=${s.cpuCores + T(' هسته', ' cores')} /><${Ring} name="RAM" v=${pct(s.mem)} note=${of(s.mem)} /><${Ring} name="Swap" v=${pct(s.swap)} note=${of(s.swap)} /><${Ring} name=${T('دیسک', 'Disk')} v=${pct(s.disk)} note=${of(s.disk)} />` : ''}</div></div>
    <${Xray} s=${s} again=${again} />
    <${Speed} s=${s} />
    ${can('accessXraySettings') ? html`<${Tunnel} />` : html`<div class="box c4"><div class="hd"><h2>${T('ترافیک کل سرور', 'Total traffic')}</h2></div>${s && html`<dl class="kv"><dt>${T('دریافت', 'Received')}</dt><dd class="ltr">${bytes(s.netTraffic.recv)}</dd><dt>${T('ارسال', 'Sent')}</dt><dd class="ltr">${bytes(s.netTraffic.sent)}</dd></dl>`}</div>`}
    ${mayList && html`<div class="box c8"><div class="hd"><h2>${T('اینباندها', 'Inbounds')}</h2><${Btn} kind="end" on=${() => go('inbounds')}>${T('همه', 'All')}<//></div>
      ${list && !list.length ? html`<${Empty}>${T('هنوز کانفیگی نداری.', 'No configs yet.')}<br/><br/><${Btn} kind="main" icon="zap" on=${() => go('inbounds')}>${T('ساخت کانفیگ‌ها', 'Make configs')}<//><//>` : html`<div class="scroll"><table class="t"><thead><tr><th>${T('اسم', 'Name')}</th><th>${T('پروتکل', 'Protocol')}</th><th>${T('پورت', 'Port')}</th><th>${T('کاربر', 'Users')}</th><th>${T('آنلاین', 'Online')}</th><th>${T('ترافیک', 'Traffic')}</th></tr></thead>
        <tbody>${(list || []).slice(0, 8).map((r) => { const c = r.clientStats || [], n = c.filter((x) => set.has(x.email)).length; return html`<tr key=${r.id} class=${r.enable ? '' : 'off'}><td class="nm">${r.remark || protoOf(r)}</td><td><${Proto} p=${r.protocol} />${carries(r).map((x) => html`<span class="tag">${x}</span>`)}</td><td class="ltr">${r.port}</td><td>${c.length}</td><td><${Dot} on=${n} />${n}</td><td class="ltr">${bytes(r.up + r.down)}</td></tr>`; })}</tbody></table></div>`}</div>
    <div class="box c4"><div class="hd"><h2>${T('آنلاین‌ها', 'Online')}</h2><span class="end"><b>${on.length}</b> ${T('نفر', '')}</span></div>
      ${on.length ? html`<ul class="on-list">${on.slice(0, 8).map(([e, r]) => html`<li key=${e}><${Dot} on=${true} /><${Ltr} cls="nm">${e}<//><span class="end"><${Ltr}>${mbps(r)} Mbps<//></span></li>`)}</ul>` : html`<${Note}>${T('الان کسی وصل نیست.', 'Nobody is connected now.')}<//>`}</div>`}
  </div>`;
}
const protoOf = (r) => r.protocol + ' ' + r.port;
