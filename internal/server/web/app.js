(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  };

  let token = '';
  let current = null;
  const buttons = new Map();

  const request = (path) => fetch(path, {
    headers: token ? { Authorization: 'Bearer ' + token } : {},
    credentials: 'omit',
    cache: 'no-store',
  });

  const lock = (msg) => {
    token = '';
    document.body.classList.add('locked');
    $('gatemsg').textContent = msg || '';
    $('key').focus();
  };

  const api = async (path) => {
    const r = await request(path);
    const body = await r.json().catch(() => null);
    if (r.status === 401) {
      lock('that key was not accepted');
      throw new Error('the door is locked');
    }
    if (!r.ok) throw new Error(body && body.error ? body.error : 'request failed (' + r.status + ')');
    return body;
  };

  const SVG = 'http://www.w3.org/2000/svg';
  const svg = (tag, attrs, text) => {
    const e = document.createElementNS(SVG, tag);
    for (const k of Object.keys(attrs)) e.setAttribute(k, attrs[k]);
    if (text !== undefined) e.textContent = text;
    return e;
  };
  const TEXT = '︎';
  const SIGNS = ['♈', '♉', '♊', '♋', '♌', '♍', '♎', '♏', '♐', '♑', '♒', '♓'].map((g) => g + TEXT);
  const GLYPHS = new Map([
    ['Sun', '☉'], ['Moon', '☽'], ['Mercury', '☿'], ['Venus', '♀' + TEXT], ['Mars', '♂' + TEXT],
    ['Jupiter', '♃'], ['Saturn', '♄'], ['Uranus', '♅'], ['Neptune', '♆'], ['Pluto', '♇'], ['North Node', '☊'],
  ]);
  const mod = (x) => ((x % 360) + 360) % 360;

  const drawWheel = (res) => {
    const box = $('wheel');
    box.replaceChildren();
    if (!Array.isArray(res.placements)) return;
    const h = res.houses;
    const asc = h ? h.ascendant.longitude : 0;
    const pt = (lon, r) => {
      const a = (180 + lon - asc) * Math.PI / 180;
      return [r * Math.cos(a), -r * Math.sin(a)];
    };
    const line = (lonA, rA, lonB, rB, cls) => {
      const [x1, y1] = pt(lonA, rA);
      const [x2, y2] = pt(lonB, rB);
      return svg('line', { x1, y1, x2, y2, class: cls });
    };
    const label = (lon, r, text, cls) => {
      const [x, y] = pt(lon, r);
      return svg('text', { x, y, class: cls }, text);
    };
    const root = svg('svg', { viewBox: '-225 -225 450 450', role: 'img', 'aria-label': 'chart wheel' });
    for (const r of [200, 170, 70]) root.append(svg('circle', { cx: 0, cy: 0, r, class: 'ring' }));
    for (let i = 0; i < 12; i++) {
      root.append(line(i * 30, 170, i * 30, 200, 'ring'));
      root.append(label(i * 30 + 15, 185, SIGNS[i], 'sign el' + (i % 4)));
    }
    for (let d = 0; d < 360; d += 5) root.append(line(d, 170, d, d % 10 ? 166 : 162, 'tick'));
    const where = new Map();
    if (h) {
      h.cusps.forEach((c, i) => {
        root.append(line(c, 70, c, 170, i % 3 === 0 ? 'angle' : 'house'));
        root.append(label(c + mod(h.cusps[(i + 1) % 12] - c) / 2, 82, String(i + 1), 'housenum'));
      });
      const mc = h.midheaven.longitude;
      for (const [name, lon] of [['AC', asc], ['DC', asc + 180], ['MC', mc], ['IC', mc + 180]]) {
        root.append(line(lon, 200, lon, 208, 'angle'));
        root.append(label(lon, 217, name, 'anglename'));
      }
      where.set('Ascendant', asc);
      where.set('Midheaven', mc);
    }
    const spots = res.placements.map((p) => ({ p, at: p.longitude })).sort((a, b) => a.p.longitude - b.p.longitude);
    for (let pass = 0; pass < 40; pass++) {
      for (let i = 0; i < spots.length; i++) {
        const a = spots[i];
        const b = spots[(i + 1) % spots.length];
        const gap = mod(b.at - a.at);
        if (a !== b && gap < 9) {
          a.at -= (9 - gap) / 2;
          b.at += (9 - gap) / 2;
        }
      }
    }
    for (const { p, at } of spots) {
      where.set(p.body, p.longitude);
      root.append(line(p.longitude, 170, p.longitude, 161, 'mark'));
      root.append(line(p.longitude, 161, at, 150, 'mark'));
      const g = label(at, 138, GLYPHS.get(p.body) || p.body.slice(0, 2), 'planet');
      g.append(svg('title', {}, p.body + ' ' + Math.floor(p.sign_degree) + '° ' + p.sign + (p.retrograde ? ' retrograde' : '')));
      root.append(g);
      root.append(label(at, 117, Math.floor(p.sign_degree) + '°', 'pdeg'));
      if (p.retrograde) root.append(label(at, 102, '℞', 'retro'));
    }
    if (Array.isArray(res.aspects) && !res.natal) {
      for (const a of res.aspects) {
        if (a.aspect === 'conjunction' || !where.has(a.a) || !where.has(a.b)) continue;
        root.append(line(where.get(a.a), 70, where.get(a.b), 70, 'asp ' + a.aspect));
      }
    }
    box.append(root);
  };

  const show = (entry) => {
    const res = entry.result || {};
    $('stamp').textContent = entry.oracle + ' · ' + new Date(entry.at).toLocaleString() +
      (entry.id !== undefined ? ' · journal no. ' + entry.id : '');
    drawWheel(res);
    const sw = $('swatch');
    sw.hidden = !(typeof res.hex === 'string' && /^#[0-9a-fA-F]{6}$/.test(res.hex));
    if (!sw.hidden) sw.style.background = res.hex;
    $('text').textContent = entry.text;
    $('json').textContent = JSON.stringify(res, null, 2);
    $('reading').hidden = false;
    $('reading').scrollIntoView({ behavior: 'smooth', block: 'start' });
  };

  const loadJournal = async () => {
    const list = $('entries');
    try {
      const entries = await api('/v1/history?limit=40');
      list.replaceChildren();
      $('journalmsg').textContent = entries.length ? '' : 'nothing cast yet.';
      for (const e of entries) {
        const b = el('button', 'entry');
        b.type = 'button';
        b.append(el('span', 'ename', e.oracle), el('span', 'dim', new Date(e.at).toLocaleString()), el('span', 'eline', e.text.split('\n')[0]));
        b.addEventListener('click', () => show(e));
        const li = el('li');
        li.append(b);
        list.append(li);
      }
    } catch (err) {
      list.replaceChildren();
      $('journalmsg').textContent = err.message;
    }
  };

  const select = (o, button) => {
    current = o;
    for (const b of document.querySelectorAll('#oracles button')) b.classList.toggle('on', b === button);
    $('oname').textContent = o.name;
    $('oshort').textContent = o.short + (o.record ? ' · kept in the journal' : '');
    $('err').textContent = '';
    $('reading').hidden = true;
    const fields = $('fields');
    fields.replaceChildren();
    for (const p of o.params) {
      const row = el('label', 'field');
      row.append(el('span', 'fname', p.name));
      let input;
      if (p.bool) {
        input = el('input');
        input.type = 'checkbox';
      } else if (o.variadic && p.name === o.positional) {
        input = el('textarea');
        input.rows = 4;
        input.placeholder = 'one per line';
      } else {
        input = el('input');
        input.type = 'text';
        input.placeholder = p.default;
        input.spellcheck = false;
        input.autocomplete = 'off';
        if (p.name === 'tz') input.setAttribute('list', 'zones');
        if (p.name === 'profile') input.setAttribute('list', 'profiles');
      }
      input.name = p.name;
      row.append(input, el('span', 'hint', p.usage));
      fields.append(row);
    }
  };

  $('cast').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    if (!current) return;
    const q = new URLSearchParams();
    for (const input of $('fields').querySelectorAll('input, textarea')) {
      if (input.type === 'checkbox') {
        if (input.checked) q.append(input.name, 'true');
      } else if (input.tagName === 'TEXTAREA') {
        for (const v of input.value.split('\n')) if (v.trim()) q.append(input.name, v.trim());
      } else if (input.value.trim()) {
        q.append(input.name, input.value.trim());
      }
    }
    $('err').textContent = '';
    try {
      const res = await api('/v1/cast/' + encodeURIComponent(current.name) + '?' + q);
      show(res);
      if (res.id !== undefined) loadJournal();
    } catch (err) {
      $('err').textContent = err.message;
    }
  });

  const loadProfiles = async () => {
    let names = [];
    try {
      names = await api('/v1/profiles');
    } catch (err) {
      names = [];
    }
    $('profiles').replaceChildren(...names.map((n) => new Option(n)));
    const box = $('people');
    box.replaceChildren();
    if (!names.length || !buttons.has('natal')) return;
    box.append(el('h2', '', 'profiles'));
    for (const n of names) {
      const b = el('button', 'person', n);
      b.type = 'button';
      b.title = 'natal chart for ' + n;
      b.addEventListener('click', () => {
        const natal = buttons.get('natal');
        select(natal.o, natal.b);
        $('fields').querySelector('[name=profile]').value = n;
        $('cast').requestSubmit();
      });
      box.append(b);
    }
  };

  const moonline = async () => {
    try {
      const m = (await api('/v1/cast/moon')).result;
      $('moonline').textContent = m.emoji + ' ' + m.phase.toLowerCase() + ' in ' + m.sign + (m.void ? ' · void of course' : '');
    } catch (err) {
      $('moonline').textContent = '';
    }
  };

  $('gate').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    token = $('key').value.trim();
    $('gatemsg').textContent = '';
    let status;
    try {
      status = (await request('/v1/history?limit=1')).status;
    } catch (err) {
      lock('the oracle did not answer');
      return;
    }
    if (status === 401 || status === 403) {
      lock('that key was not accepted');
      return;
    }
    $('key').value = '';
    document.body.classList.remove('locked');
    loadJournal();
    moonline();
    loadProfiles();
  });

  const start = async () => {
    const nav = $('oracles');
    let list;
    try {
      const r = await request('/v1/');
      if (!r.ok) throw new Error('status ' + r.status);
      list = await r.json();
    } catch (err) {
      $('gatemsg').textContent = 'the oracle did not answer';
      return;
    }
    for (const [title, kept] of [['castings', true], ['sky and tools', false]]) {
      nav.append(el('h2', '', title));
      for (const o of list.filter((x) => x.record === kept)) {
        const b = el('button', '', o.name);
        b.type = 'button';
        b.title = o.short;
        b.addEventListener('click', () => select(o, b));
        nav.append(b);
        buttons.set(o.name, { o, b });
        if (!current) select(o, b);
      }
    }
    if (typeof Intl.supportedValuesOf === 'function') {
      for (const z of Intl.supportedValuesOf('timeZone')) $('zones').append(new Option(z));
    }
    $('key').focus();
  };

  const pick = $('themepick');
  pick.value = document.documentElement.dataset.theme;
  pick.addEventListener('change', () => {
    const link = $('theme');
    link.href = '/static/themes/' + pick.value + '.css' + new URL(link.href).search;
    document.documentElement.dataset.theme = pick.value;
    try {
      localStorage.setItem('themeSettings', JSON.stringify({ activeTheme: pick.value }));
    } catch (err) {}
  });

  const bg = $('bg');
  const ctx = bg.getContext('2d');
  let stars = [];
  let moving = !matchMedia('(prefers-reduced-motion: reduce)').matches;
  let last = 0;
  let windowStart = 0;
  let frames = 0;

  const paint = (t) => {
    ctx.clearRect(0, 0, bg.width, bg.height);
    ctx.fillStyle = getComputedStyle(document.documentElement).getPropertyValue('--star').trim() || '#fff';
    for (const s of stars) {
      ctx.globalAlpha = 0.25 + 0.75 * Math.abs(Math.sin(s.phase + t * s.speed / 1800));
      ctx.fillRect(s.x, s.y, s.size, s.size);
    }
  };

  const frame = (t) => {
    if (t - last > 500) {
      windowStart = t;
      frames = 0;
    }
    last = t;
    frames++;
    paint(t);
    if (t - windowStart >= 3000) {
      if (frames / 3 < 24) {
        moving = false;
        return;
      }
      windowStart = t;
      frames = 0;
    }
    requestAnimationFrame(frame);
  };

  const sow = () => {
    bg.width = innerWidth;
    bg.height = innerHeight;
    const count = Math.min(500, Math.round(bg.width * bg.height / 5000));
    stars = Array.from({ length: count }, () => ({
      x: Math.random() * bg.width,
      y: Math.random() * bg.height,
      size: Math.random() < 0.9 ? 1 : 2,
      phase: Math.random() * Math.PI * 2,
      speed: 0.3 + Math.random(),
    }));
    if (!moving) paint(0);
  };

  addEventListener('resize', sow);
  $('theme').addEventListener('load', () => {
    if (!moving) paint(0);
  });
  sow();
  if (moving) requestAnimationFrame(frame);
  start();
})();
