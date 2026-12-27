(() => {
  'use strict';

  const $ = (id) => document.getElementById(id);
  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  };
  const button = (text, cls, onclick) => {
    const b = el('button', cls, text);
    b.type = 'button';
    b.addEventListener('click', onclick);
    return b;
  };

  const KEY = 'omenKey';
  let key = '';
  try {
    key = sessionStorage.getItem(KEY) || '';
  } catch (err) {}
  let current = null;
  let turn = 0;
  let profiles = [];
  const oracles = new Map();
  const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;

  const remember = (value) => {
    key = value;
    try {
      if (value) sessionStorage.setItem(KEY, value);
      else sessionStorage.removeItem(KEY);
    } catch (err) {}
  };

  const lock = (msg) => {
    document.body.classList.add('locked');
    if ($('ask').open) $('ask').close();
    $('gatemsg').textContent = msg || '';
    $('key').focus();
  };

  const send = (method, path, body) => {
    const headers = {};
    if (key) headers['X-Omen-Key'] = key;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    return fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      credentials: 'same-origin',
      cache: 'no-store',
    });
  };

  const resume = async () => {
    if (!key) return false;
    const used = key;
    const r = await send('GET', '/v1/session');
    if (r.status === 204) return true;
    if (r.status !== 401 && r.status !== 403) throw new Error('status ' + r.status);
    if (used === key) remember('');
    return false;
  };

  const api = async (path, method = 'GET', body) => {
    const used = key;
    let r;
    let shut;
    try {
      r = await send(method, path, body);
      shut = r.status === 401 || (r.status === 403 && !await resume());
    } catch (err) {
      throw new Error('the oracle did not answer');
    }
    const out = r.status === 204 ? null : await r.json().catch(() => null);
    if (shut) {
      if (used === key || !key) {
        remember('');
        lock('the session ended. run omen open again.');
      }
      throw new Error('the door is locked');
    }
    if (!r.ok) throw new Error(out && out.error ? out.error : 'request failed (' + r.status + ')');
    return out;
  };

  const ask = (question, verb) => new Promise((done) => {
    const dlg = $('ask');
    $('askq').textContent = question;
    $('ask-yes').textContent = verb;
    dlg.returnValue = '';
    dlg.addEventListener('close', () => done(dlg.returnValue === 'yes'), { once: true });
    dlg.showModal();
    $('ask-no').focus();
  });
  $('ask-yes').addEventListener('click', () => $('ask').close('yes'));
  $('ask-no').addEventListener('click', () => $('ask').close());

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
    $('reading').scrollIntoView({ behavior: calm ? 'auto' : 'smooth', block: 'start' });
  };

  const VIEWS = ['cast', 'profiles', 'journal', 'daemon'];
  const viewName = () => {
    const v = location.hash.slice(1);
    return VIEWS.includes(v) ? v : 'cast';
  };
  const reveal = (name) => {
    for (const v of VIEWS) $('view-' + v).hidden = v !== name;
    for (const a of $('views').querySelectorAll('a')) {
      if (a.dataset.view === name) a.setAttribute('aria-current', 'page');
      else a.removeAttribute('aria-current');
    }
  };
  const go = (name) => {
    reveal(name);
    if (viewName() !== name) location.hash = name;
  };

  const select = (o) => {
    turn++;
    current = o;
    for (const [name, x] of oracles) x.button.classList.toggle('on', name === o.name);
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
      } else if (p.name === 'profile') {
        input = el('select');
        offerProfiles(input);
      } else {
        input = el('input');
        input.type = 'text';
        input.placeholder = p.default;
        input.spellcheck = false;
        input.autocomplete = 'off';
        if (p.name === 'tz') input.setAttribute('list', 'zones');
      }
      input.name = p.name;
      row.append(input, el('span', 'hint', p.usage));
      fields.append(row);
    }
  };

  const offerProfiles = (input) => {
    const chosen = input.value;
    const fallback = profiles.find((p) => p.default);
    input.replaceChildren(new Option(fallback ? 'no one named (' + fallback.name + ' if no date)' : 'no one named', ''),
      ...profiles.map((p) => new Option(p.label ? p.name + ' · ' + p.label : p.name, p.name)));
    input.value = profiles.some((p) => p.name === chosen) ? chosen : '';
  };

  const fill = (params) => {
    for (const input of $('fields').querySelectorAll('input, textarea, select')) {
      const values = Object.hasOwn(params, input.name) ? params[input.name] : [];
      if (input.type === 'checkbox') input.checked = values[0] === 'true';
      else if (input.tagName === 'TEXTAREA') input.value = values.join('\n');
      else input.value = values[0] || '';
    }
  };

  const gather = () => {
    const q = new URLSearchParams();
    for (const input of $('fields').querySelectorAll('input, textarea, select')) {
      if (input.type === 'checkbox') {
        if (input.checked) q.append(input.name, 'true');
      } else if (input.tagName === 'TEXTAREA') {
        for (const v of input.value.split('\n')) if (v.trim()) q.append(input.name, v.trim());
      } else if (input.value.trim()) {
        q.append(input.name, input.value.trim());
      }
    }
    return q;
  };

  const cast = async (oracle, q) => {
    const mine = ++turn;
    $('err').textContent = '';
    try {
      const res = await api('/v1/cast/' + encodeURIComponent(oracle) + '?' + q);
      if (res.id !== undefined) loadLately();
      if (mine === turn) show(res);
    } catch (err) {
      if (mine === turn) $('err').textContent = err.message;
    }
  };

  $('casting').addEventListener('submit', (ev) => {
    ev.preventDefault();
    if (current) cast(current.name, gather());
  });

  const castFor = (oracle, name) => {
    const x = oracles.get(oracle);
    if (!x) return;
    select(x.o);
    fill({ profile: [name] });
    go('cast');
    cast(oracle, gather());
  };

  const reopen = (e) => {
    turn++;
    const x = oracles.get(e.oracle);
    if (x) select(x.o);
    go('cast');
    show(e);
  };

  const again = (e) => {
    const x = oracles.get(e.oracle);
    if (!x) return;
    select(x.o);
    const params = e.params || {};
    fill(params);
    go('cast');
    const q = new URLSearchParams();
    for (const k of Object.keys(params)) for (const v of params[k]) q.append(k, v);
    cast(e.oracle, q);
  };

  const headline = (text) => {
    const lines = text.split('\n');
    return lines.find((l) => !l.startsWith('──')) ?? lines[0];
  };

  const entryButton = (e) => {
    const b = button(undefined, 'entry', () => reopen(e));
    b.append(el('span', 'ename', e.oracle), el('span', 'dim', new Date(e.at).toLocaleString()), el('span', 'eline', headline(e.text)));
    return b;
  };

  const loadLately = async () => {
    try {
      const entries = await api('/v1/history?limit=8');
      $('latelymsg').textContent = entries.length ? '' : 'nothing cast yet.';
      $('recent').replaceChildren(...entries.map((e) => {
        const li = el('li');
        li.append(entryButton(e));
        return li;
      }));
    } catch (err) {
      $('recent').replaceChildren();
      $('latelymsg').textContent = err.message;
    }
  };

  const PAGE = 40;
  let search = 0;
  let oldest = 0;

  const journalRow = (e) => {
    const li = el('li');
    const acts = el('div', 'row acts');
    const redo = button('cast again', '', () => again(e));
    const drop = button('delete', 'danger', async () => {
      if (!await ask('tear journal no. ' + e.id + ' (' + e.oracle + ') out of the journal?', 'delete')) return;
      try {
        await api('/v1/history/' + e.id, 'DELETE');
        li.remove();
        $('journalmsg').textContent = $('entries').children.length ? '' : 'nothing left on this page.';
        $('j-q').focus();
      } catch (err) {
        fail.textContent = err.message;
      }
    });
    const fail = el('p', 'err');
    fail.setAttribute('role', 'alert');
    redo.disabled = !oracles.has(e.oracle);
    acts.append(redo, drop);
    li.append(entryButton(e), acts, fail);
    return li;
  };

  const loadJournal = async (older) => {
    const mine = ++search;
    const q = new URLSearchParams({ limit: PAGE });
    if ($('j-oracle').value) q.set('oracle', $('j-oracle').value);
    if ($('j-q').value) q.set('q', $('j-q').value);
    if (older) q.set('before', oldest);
    $('more').disabled = true;
    try {
      const entries = await api('/v1/history?' + q);
      if (mine !== search) return;
      if (!older) $('entries').replaceChildren();
      $('entries').append(...entries.map(journalRow));
      if (entries.length) oldest = entries[entries.length - 1].id;
      $('more').hidden = entries.length < PAGE;
      $('journalmsg').textContent = $('entries').children.length ? '' :
        ($('j-q').value || $('j-oracle').value ? 'nothing matches.' : 'nothing cast yet.');
    } catch (err) {
      if (mine !== search) return;
      if (!older) {
        $('entries').replaceChildren();
        $('more').hidden = true;
      }
      $('journalmsg').textContent = err.message;
    }
    $('more').disabled = false;
  };

  let typing;
  $('j-q').addEventListener('input', () => {
    clearTimeout(typing);
    typing = setTimeout(() => loadJournal(false), 250);
  });
  $('j-oracle').addEventListener('change', () => loadJournal(false));
  $('more').addEventListener('click', () => loadJournal(true));
  $('j-clear').addEventListener('click', async () => {
    if (!await ask('burn the whole journal? every entry goes, whatever the filter shows.', 'burn it')) return;
    try {
      await api('/v1/history', 'DELETE');
      await loadJournal(false);
    } catch (err) {
      $('journalmsg').textContent = err.message;
    }
  });

  let editing = null;
  let dirty = false;
  let kept = null;
  let sheet = 0;
  let strokes = 0;
  let roll = 0;
  let lookup = 0;
  let hunting = 0;
  let theirs = null;
  let from = { place: '', lat: '', lon: '' };
  let warned = '';

  const coords = () => ({
    place: $('p-place').value.trim(),
    lat: $('p-lat').value.trim(),
    lon: $('p-lon').value.trim(),
  });

  const conflict = (fresh) => {
    theirs = fresh;
    $('p-changed').hidden = !fresh;
    if (fresh) $('formmsg').textContent = 'the stored copy changed since you opened this. load it, or save over it on purpose.';
  };

  const forgetPlaces = () => {
    lookup++;
    clearTimeout(hunting);
    hunting = 0;
    $('matches').replaceChildren();
  };

  const markProfile = () => {
    for (const b of $('folk').querySelectorAll('button')) {
      if (editing && b.dataset.name === editing.name) b.setAttribute('aria-current', 'true');
      else b.removeAttribute('aria-current');
    }
    $('p-default').disabled = !editing || profiles.some((p) => p.name === editing.name && p.default);
  };

  const first = (params, name) => (Object.hasOwn(params, name) ? params[name][0] : '');

  const edit = (p) => {
    editing = p;
    dirty = false;
    sheet++;
    $('person').reset();
    forgetPlaces();
    for (const id of ['formmsg', 'placemsg']) $(id).textContent = '';
    conflict(null);
    warned = '';
    $('personhead').textContent = p ? p.name : 'a new soul';
    $('deeds').hidden = !p;
    const params = p ? p.params : {};
    $('p-name').value = p ? p.name : '';
    for (const k of ['label', 'place', 'note']) $('p-' + k).value = p ? p[k] : '';
    for (const k of ['lat', 'lon', 'tz', 'houses']) $('p-' + k).value = first(params, k);
    from = coords();

    const date = first(params, 'date');
    const m = /^(\d{4}-\d\d-\d\d)(?:[T ](\d{1,2}):(\d\d))?/.exec(date);
    $('p-date').value = m ? m[1] : '';
    $('p-time').value = m && m[2] ? m[2].padStart(2, '0') + ':' + m[3] : '';
    $('p-unknown').checked = Boolean(m) && m[1] === date;
    $('p-time').disabled = $('p-unknown').checked;
    const plain = m && m[0] === date && (!m[2] || m[2].length === 2);
    kept = date && !plain ? { date, day: $('p-date').value, time: $('p-time').value } : null;
    $('p-kept').hidden = !kept;
    $('p-kept').textContent = kept ? 'saved as ' + date + '. it stays so unless you change the date or time, which are then read in the zone below.' : '';
    markProfile();
  };

  const mayLeave = async () => !dirty || ask('leave the unsaved changes behind?', 'discard');

  const stored = (p) => JSON.stringify({ ...p, default: false });

  const settle = () => {
    if (!editing) return;
    const fresh = profiles.find((p) => p.name === editing.name) || null;
    if (fresh && stored(fresh) === stored(editing)) {
      if (!theirs) return;
      conflict(null);
      $('formmsg').textContent = '';
      return;
    }
    if (!dirty) {
      const msg = $('formmsg').textContent;
      edit(fresh);
      $('formmsg').textContent = msg;
      return;
    }
    conflict(fresh);
    if (!fresh) $('formmsg').textContent = 'this one was struck from the book elsewhere. duplicate it to write it again.';
  };

  const loadProfiles = async () => {
    const mine = ++roll;
    let list;
    try {
      list = await api('/v1/profile-data');
    } catch (err) {
      if (mine !== roll) return;
      profiles = [];
      $('folk').replaceChildren();
      $('people').replaceChildren();
      $('folkempty').textContent = '';
      $('folkmsg').textContent = err.message;
      return;
    }
    if (mine !== roll) return;
    profiles = list;
    $('folkmsg').textContent = '';
    $('folkempty').textContent = profiles.length ? '' : 'no one is written here yet.';
    $('folk').replaceChildren(...profiles.map((p) => {
      const li = el('li');
      const b = button(undefined, 'entry', async () => {
        if (await mayLeave()) edit(p);
      });
      b.dataset.name = p.name;
      b.append(el('span', 'ename', p.name), el('span', 'chosen', p.default ? '★ default' : ''),
        el('span', 'eline', [p.label, p.place].filter(Boolean).join(' · ') || first(p.params, 'date')));
      li.append(b);
      return li;
    }));
    const box = $('people');
    box.replaceChildren();
    if (profiles.length && oracles.has('natal')) {
      box.append(el('h2', '', 'profiles'));
      for (const p of profiles) {
        const b = button(p.name, 'person', () => castFor('natal', p.name));
        b.title = 'natal chart for ' + p.name;
        box.append(b);
      }
    }
    const picker = $('fields').querySelector('select[name=profile]');
    if (picker) offerProfiles(picker);
    settle();
    markProfile();
  };

  const written = () => {
    const params = {};
    const put = (k, v) => {
      if (v) params[k] = [v];
    };
    const day = $('p-date').value;
    const time = $('p-unknown').checked ? '' : $('p-time').value;
    if (kept && day === kept.day && time === kept.time) put('date', kept.date);
    else put('date', time ? day + ' ' + time : day);
    for (const k of ['lat', 'lon', 'tz', 'houses']) put(k, $('p-' + k).value.trim());
    return {
      name: $('p-name').value,
      label: $('p-label').value.trim(),
      place: $('p-place').value.trim(),
      note: $('p-note').value.replace(/\r\n?/g, '\n'),
      params,
    };
  };

  const profilePath = (name) => '/v1/profiles/' + encodeURIComponent(name);

  $('person').addEventListener('input', () => {
    dirty = true;
    strokes++;
  });
  $('p-unknown').addEventListener('change', () => {
    $('p-time').disabled = $('p-unknown').checked;
  });

  $('person').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const save = $('p-save');
    if (save.disabled) return;
    $('formmsg').textContent = '';
    const untouched = kept && $('p-date').value === kept.day && $('p-time').value === kept.time;
    if (!$('p-unknown').checked && !$('p-time').value && !untouched) {
      $('formmsg').textContent = 'give the time of birth, or tick time unknown.';
      $('p-time').focus();
      return;
    }
    const p = written();
    const now = coords();
    if (from.place && now.place && now.place !== from.place && now.place !== warned &&
      now.lat + now.lon && now.lat === from.lat && now.lon === from.lon) {
      warned = now.place;
      $('formmsg').textContent = 'lat and lon are still those of ' + from.place + ': pick a city, change them, or save again to keep them.';
      return;
    }
    const was = ev.submitter === $('p-over') && theirs ? theirs : editing;
    if (was) p.rev = was.rev;
    const mine = sheet;
    const typed = strokes;
    save.disabled = true;
    try {
      const saved = was ? await api(profilePath(was.name), 'PUT', p) : await api('/v1/profiles', 'POST', p);
      if (mine !== sheet) {
        await loadProfiles();
        return;
      }
      conflict(null);
      if (typed === strokes) {
        edit(saved);
      } else {
        editing = saved;
        $('personhead').textContent = saved.name;
        $('deeds').hidden = false;
      }
      const shown = sheet;
      await loadProfiles();
      if (shown === sheet) $('formmsg').textContent = 'written down.';
    } catch (err) {
      const fresh = was && await api(profilePath(was.name)).catch(() => null);
      if (mine !== sheet) $('folkmsg').textContent = p.name + ' was not saved: ' + err.message;
      else if (fresh && fresh.rev !== was.rev) conflict(fresh);
      else $('formmsg').textContent = err.message;
    } finally {
      save.disabled = false;
    }
  });

  $('fresh').addEventListener('click', async () => {
    if (!await mayLeave()) return;
    edit(null);
    $('p-name').focus();
  });
  $('p-copy').addEventListener('click', () => {
    const name = (editing.name.slice(0, 27) + '-copy');
    editing = null;
    dirty = true;
    sheet++;
    conflict(null);
    $('p-name').value = name;
    $('personhead').textContent = 'a new soul';
    $('deeds').hidden = true;
    $('formmsg').textContent = 'a copy. save it to keep it.';
    markProfile();
    $('p-name').focus();
  });
  $('p-load').addEventListener('click', () => {
    edit(theirs);
    loadProfiles();
    $('p-name').focus();
  });
  $('p-natal').addEventListener('click', () => castFor('natal', editing.name));
  $('p-transits').addEventListener('click', () => castFor('transits', editing.name));
  $('p-default').addEventListener('click', async () => {
    $('formmsg').textContent = '';
    const { name } = editing;
    const mine = sheet;
    try {
      await api('/v1/default-profile', 'PUT', { name });
      await loadProfiles();
      if (mine === sheet) $('formmsg').textContent = name + ' is the default now.';
    } catch (err) {
      if (mine === sheet) $('formmsg').textContent = err.message;
    }
  });
  $('p-delete').addEventListener('click', async () => {
    const { name } = editing;
    if (!await ask('strike ' + name + ' from the book? their birth data goes with them.', 'delete')) return;
    try {
      await api(profilePath(name), 'DELETE');
      if (editing && editing.name === name) edit(null);
      await loadProfiles();
      $('p-name').focus();
    } catch (err) {
      $('formmsg').textContent = err.message;
    }
  });

  const pickPlace = (p) => {
    forgetPlaces();
    $('p-place').value = p.label;
    $('p-lat').value = p.lat;
    $('p-lon').value = p.lon;
    $('p-tz').value = p.tz;
    from = coords();
    warned = '';
    $('placemsg').textContent = p.label + ': ' + p.lat + ', ' + p.lon + ', ' + p.tz;
    dirty = true;
    strokes++;
    $('p-place').focus();
  };

  const findPlaces = async () => {
    clearTimeout(hunting);
    hunting = 0;
    const mine = ++lookup;
    const q = $('p-place').value.trim();
    let found = [];
    let msg = '';
    if (q) {
      try {
        found = await api('/v1/places?' + new URLSearchParams({ q }));
        msg = found.length ? '' : 'no such place in the atlas. coordinates can be typed below.';
      } catch (err) {
        msg = err.message;
      }
    }
    if (mine !== lookup) return;
    $('placemsg').textContent = msg;
    $('matches').replaceChildren(...found.map((p) => {
      const li = el('li');
      const b = button(undefined, 'place', () => pickPlace(p));
      b.append(el('span', '', p.label), el('span', 'dim', p.tz));
      li.append(b);
      return li;
    }));
  };

  $('p-place').addEventListener('input', () => {
    forgetPlaces();
    $('placemsg').textContent = '';
    hunting = setTimeout(findPlaces, 200);
  });
  const walk = (ev) => {
    const list = [...$('matches').querySelectorAll('button')];
    const at = list.indexOf(ev.target);
    if (ev.key === 'ArrowDown' && list.length) {
      list[Math.min(at + 1, list.length - 1)].focus();
    } else if (ev.key === 'ArrowUp' && at >= 0) {
      (at ? list[at - 1] : $('p-place')).focus();
    } else if (ev.key === 'Escape') {
      forgetPlaces();
      $('p-place').focus();
    } else if (ev.key === 'Enter' && at < 0) {
      if (hunting) findPlaces();
      else if (list.length) list[0].click();
    } else {
      return;
    }
    ev.preventDefault();
  };
  $('p-place').addEventListener('keydown', walk);
  $('matches').addEventListener('keydown', walk);

  let exported = '';
  $('export').addEventListener('click', async () => {
    $('folkmsg').textContent = '';
    try {
      const data = await api('/v1/profile-data');
      URL.revokeObjectURL(exported);
      const file = data.map(({ rev, ...p }) => p);
      exported = URL.createObjectURL(new Blob([JSON.stringify(file, null, 2) + '\n'], { type: 'application/json' }));
      const a = el('a');
      a.href = exported;
      a.download = 'omen-profiles.json';
      a.click();
    } catch (err) {
      $('folkmsg').textContent = err.message;
    }
  });

  $('import').addEventListener('click', async () => {
    const msg = $('importmsg');
    const file = $('file').files[0];
    msg.textContent = '';
    if (!file) {
      msg.textContent = 'choose a file first.';
      return;
    }
    if (file.size > 1 << 20) {
      msg.textContent = 'that file is larger than 1 MiB.';
      return;
    }
    let list;
    try {
      list = JSON.parse(await file.text());
    } catch (err) {
      list = null;
    }
    if (!Array.isArray(list)) {
      msg.textContent = 'that is not a profile export.';
      return;
    }
    try {
      await api('/v1/profile-data', 'POST', { profiles: list, replace: $('replace').checked });
      $('file').value = '';
      await loadProfiles();
      msg.textContent = list.length + (list.length === 1 ? ' profile' : ' profiles') + ' written in.';
    } catch (err) {
      msg.textContent = err.message;
    }
  });

  const knock = async () => {
    $('d-addr').textContent = location.host;
    $('d-state').textContent = 'listening…';
    try {
      const r = await send('GET', '/healthz');
      if (!r.ok) throw new Error('status ' + r.status);
      const h = await r.json();
      $('d-state').textContent = h.status === 'ok' ? 'awake' : h.status;
      $('d-version').textContent = h.version;
    } catch (err) {
      $('d-state').textContent = 'not answering';
      $('d-version').textContent = '';
    }
  };
  $('knock').addEventListener('click', knock);
  $('logout').addEventListener('click', async () => {
    try {
      await api('/v1/session', 'DELETE');
      remember('');
      location.replace(location.pathname);
    } catch (err) {
      $('daemonmsg').textContent = err.message;
    }
  });

  const moonline = async () => {
    try {
      const m = (await api('/v1/cast/moon')).result;
      $('moonline').textContent = m.emoji + ' ' + m.phase.toLowerCase() + ' in ' + m.sign + (m.void ? ' · void of course' : '');
    } catch (err) {
      $('moonline').textContent = '';
    }
  };

  const enter = () => {
    if (document.body.classList.contains('locked')) return;
    const view = viewName();
    reveal(view);
    if (view === 'cast') loadLately();
    else if (view === 'journal') loadJournal(false);
    else if (view === 'daemon') knock();
    else loadProfiles();
  };

  const unlock = () => {
    document.body.classList.remove('locked');
    $('gatemsg').textContent = '';
    moonline();
    if (viewName() !== 'profiles') loadProfiles();
    enter();
  };

  const login = async (secret) => {
    const r = await send('POST', '/v1/session', secret);
    if (!r.ok) return false;
    remember((await r.json()).key);
    return true;
  };

  const takeCode = () => {
    if (!location.hash.startsWith('#code=')) return '';
    const code = location.hash.slice('#code='.length);
    history.replaceState(null, '', location.pathname);
    return code;
  };

  const arrive = async (code) => {
    try {
      if ((code && await login({ code })) || await resume()) unlock();
      else lock(code ? 'that link has expired. run omen open again.' : '');
    } catch (err) {
      lock('the oracle did not answer');
    }
  };

  $('gate').addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const token = $('key').value.trim();
    $('gatemsg').textContent = '';
    try {
      if (!await login({ token })) {
        lock('that key was not accepted');
        return;
      }
    } catch (err) {
      lock('the oracle did not answer');
      return;
    }
    $('key').value = '';
    unlock();
  });

  document.addEventListener('visibilitychange', () => {
    if (!document.hidden && !document.body.classList.contains('locked') && viewName() === 'profiles') loadProfiles();
  });

  addEventListener('hashchange', () => {
    const code = takeCode();
    if (code) arrive(code);
    else enter();
  });

  const start = async (code) => {
    const nav = $('oracles');
    let list;
    try {
      const r = await send('GET', '/v1/');
      if (!r.ok) throw new Error('status ' + r.status);
      list = await r.json();
    } catch (err) {
      $('gatemsg').textContent = 'the oracle did not answer';
      return;
    }
    for (const [title, records] of [['castings', true], ['sky and tools', false]]) {
      nav.append(el('h2', '', title));
      for (const o of list.filter((x) => x.record === records)) {
        const b = button(o.name, '', () => select(o));
        b.title = o.short;
        nav.append(b);
        oracles.set(o.name, { o, button: b });
        if (!current) select(o);
        if (records) $('j-oracle').append(new Option(o.name));
      }
    }
    if (typeof Intl.supportedValuesOf === 'function') {
      for (const z of Intl.supportedValuesOf('timeZone')) $('zones').append(new Option(z));
    }
    edit(null);
    await arrive(code);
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
  let moving = !calm;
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
  start(takeCode());
})();
