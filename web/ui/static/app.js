import { html, render, useState, useEffect, T, boot, Asker, Empty } from './kit.js';
import { Frame, MENU, here, go, tone } from './frame.js';
import { Dashboard } from './dash.js';
import { Inbounds } from './inbounds.js';
import { Users } from './users.js';

tone();
const LATER = {
  tunnels: () => import('./tunnels.js').then((m) => m.Tunnels), nodes: () => import('./nodes.js').then((m) => m.Nodes),
  xray: () => import('./routing.js').then((m) => m.Routing), outbounds: () => import('./outbounds.js').then((m) => m.Outbounds),
  store: () => import('./store.js').then((m) => m.Store),
  bot: () => import('./bot.js').then((m) => m.Bot), admins: () => import('./admins.js').then((m) => m.Admins),
  logs: () => import('./logs.js').then((m) => m.Logs), settings: () => import('./settings.js').then((m) => m.Settings),
};
const PAGES = { '': Dashboard, inbounds: Inbounds, clients: Users };
const SAME = { core: 'settings', resellers: 'admins', features: 'bot' };

function App() {
  const [at, set] = useState(here());
  const [, loaded] = useState(0);
  const [failed, setFailed] = useState('');
  useEffect(() => { const on = () => set(here()); addEventListener('popstate', on); return () => removeEventListener('popstate', on); }, []);
  const name = SAME[at] || at;
  useEffect(() => {
    scrollTo(0, 0); setFailed('');
    document.title = ((MENU.find((m) => m[0] === name) || [])[2] || '') + ' | ' + boot.brand;
    if (!PAGES[name] && LATER[name]) LATER[name]().then((P) => { PAGES[name] = P; loaded((n) => n + 1); }, (e) => setFailed(String(e.message || e)));
  }, [name]);
  const P = PAGES[name];
  return html`<${Frame} at=${name}>${P ? html`<${P} key=${name} />` : html`<${Empty}>${failed || (LATER[name] ? T('در حال باز شدن', 'Opening') : T('این صفحه وجود ندارد.', 'There is no such page.'))}<//>`}<//><${Asker} />`;
}
render(html`<${App} />`, document.getElementById('app'));
export { go };
