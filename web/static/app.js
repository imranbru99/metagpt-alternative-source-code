(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
(() => {
  // somebody else changed the open project: show the new state, but never while a person is writing
  const box = document.querySelector('[data-live]'); if (!box || !window.live) return;
  const id = +box.dataset.live;
  const busy = () => document.querySelector('details.pop[open]') || [...box.querySelectorAll('textarea,input:not([type=hidden]):not([type=checkbox])')].some(x => x.value !== x.defaultValue) || [...box.querySelectorAll('input[type=checkbox]')].some(x => x.checked !== x.defaultChecked) || /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '');
  let wait = 0;
  window.live.addEventListener('project', e => {
    if (JSON.parse(e.data).id !== id) return;
    clearTimeout(wait);
    wait = setTimeout(async () => {
      if (!busy()) {
        try {
          const r = await fetch(location.href); if (!r.ok) throw 0;
          const d = new DOMParser().parseFromString(await r.text(), 'text/html').querySelector('[data-live]');
          if (d && !busy()) { box.innerHTML = d.innerHTML; return; }
        } catch {}
      }
      if (document.querySelector('.fresh')) return;
      const b = document.createElement('button'); b.className = 'btn fresh'; b.textContent = 'This project has changed. Show the new state'; b.onclick = () => location.reload(); document.body.append(b);
    }, 500);
  });
})();
(() => {
  // a click on a number puts it into the field “From”, a second click takes it out
  const field = document.getElementById('links'); if (!field) return;
  const list = () => field.value.toUpperCase().split(/[\s,;]+/).filter(Boolean), all = [...document.querySelectorAll('.pickno')];
  const show = () => { const now = list(); all.forEach(b => b.classList.toggle('in', now.includes(b.dataset.no))); };
  all.forEach(b => b.onclick = () => { const now = list(), i = now.indexOf(b.dataset.no); i < 0 ? now.push(b.dataset.no) : now.splice(i, 1); field.value = now.join(', '); show(); });
  field.oninput = show; show();
})();
(() => {
  // text that was typed is not lost by a wrong click
  const form = document.querySelector('form[data-guard]'); if (!form) return;
  let sent = false; form.addEventListener('submit', () => { sent = true; });
  addEventListener('beforeunload', e => { if (!sent && [...form.querySelectorAll('input:not([type=hidden]),textarea')].some(x => x.value !== x.defaultValue)) e.preventDefault(); });
})();
