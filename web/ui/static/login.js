import { html, render, useState, useRef, T, boot, get, Input, Field } from './kit.js';
import { Mark, tone } from './frame.js';

tone();

function Login() {
  const [f, set] = useState({ username: '', password: '', twoFactorCode: '' });
  const [second, setSecond] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const code = useRef();
  const go = async (e) => {
    e.preventDefault();
    const f = Object.fromEntries(new FormData(e.target)); // what the boxes hold, however it got there
    if (!f.username || !f.password) return setError(T('نام کاربری و رمز را بنویس.', 'Enter your username and password.'));
    setBusy(true); setError('');
    try {
      const r = await fetch(boot.base + 'login', { method: 'POST', body: new URLSearchParams(f), headers: { 'X-Requested-With': 'XMLHttpRequest' } });
      const msg = await r.json();
      if (msg.success) { location.href = boot.base + 'panel/'; return; }
      if (msg.obj && msg.obj.twoFactorRequired) { setSecond(true); setTimeout(() => code.current && code.current.querySelector('input').focus()); }
      else setError(msg.msg || T('نام کاربری یا رمز درست نیست.', 'Wrong username or password.'));
    } catch (err) { setError(T('پنل جواب نمی‌دهد. دوباره امتحان کن.', 'The panel does not answer. Try again.')); }
    setBusy(false);
  };
  const on = (k) => (v) => set((o) => ({ ...o, [k]: v }));
  return html`<main class="login"><form onSubmit=${go}>
    <${Mark} />
    <${Field} label=${T('نام کاربری', 'Username')}><${Input} ltr v=${f.username} set=${on('username')} name="username" autocomplete="username" autofocus /><//>
    <${Field} label=${T('رمز عبور', 'Password')}><${Input} ltr type="password" v=${f.password} set=${on('password')} name="password" autocomplete="current-password" /><//>
    ${second && html`<div ref=${code}><${Field} label=${T('کد دومرحله‌ای', 'Two-factor code')}><${Input} ltr v=${f.twoFactorCode} set=${on('twoFactorCode')} name="twoFactorCode" inputmode="numeric" autocomplete="one-time-code" maxlength="6" /><//></div>`}
    ${error && html`<p class="bad" role="alert">${error}</p>`}
    <button class="b main" type="submit" disabled=${busy}>${busy ? T('در حال ورود', 'Signing in') : T('ورود', 'Sign in')}</button>
  </form></main>`;
}
render(html`<${Login} />`, document.getElementById('app'));
