import {h, icon} from './icons.js';
import {celebrate, startWave} from './effects.js';

const $ = id => document.getElementById(id);
const CATS = ['Video', 'Music', 'Documents', 'Compressed', 'Programs', 'Images', 'Other'];
const TINT = {Video: 'v', Music: 'm', Documents: 'd', Compressed: 'c', Programs: 'p', Images: 'i', Other: 'o'};
const tint = c => `var(--${TINT[c] || 'o'})`;
let S = null, filter = 'all', query = '', selected = null, author = {};
const rows = new Map(), seen = new Map();

export function size(n) {
  if (n == null || n < 0) return 'unknown size';
  let u = 0;
  while (n >= 1024 && u < 4) { n /= 1024; u++; }
  return (u && n < 100 ? n.toFixed(1) : Math.round(n)) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][u];
}
function time(s) {
  if (s == null || s < 0) return '';
  if (s < 60) return `${s} s left`;
  if (s < 3600) return `${Math.floor(s / 60)} min ${s % 60} s left`;
  return `${Math.floor(s / 3600)} h ${Math.floor(s % 3600 / 60)} min left`;
}
const host = u => { try { return new URL(u).hostname.replace(/^www\./, ''); } catch { return ''; } };
const percent = d => d.size > 0 ? Math.min(100, d.done / d.size * 100) : 0;
const running = d => d.status === 'downloading' || d.status === 'processing';

const cap = s => s && s[0].toUpperCase() + s.slice(1);

async function api(path, body) {
  let r;
  try {
    r = await fetch('/api/' + path, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body || {})});
  } catch { throw new Error('The app is not running. Start it again from the Start menu.'); }
  if (r.status === 403) throw new Error('This window has expired. Open the app again from its tray icon.');
  const v = await r.json();
  if (v.error) v.error = cap(v.error);
  if (!r.ok) throw Object.assign(new Error(v.error), v);
  return v;
}
async function act(f, good) {
  try { const v = await f(); if (good) toast(good); return v; } catch (e) { toast(e.message, true); }
}
function toast(text, bad) {
  const box = $('toasts'), t = h('div.toast' + (bad ? '.bad' : ''), {}, icon(bad ? 'failed' : 'done'), h('span', {}, text));
  box.append(t);
  box.popover = 'manual';
  if (box.matches(':popover-open')) box.hidePopover();
  box.showPopover(); // again, so it lies above an open dialog
  setTimeout(() => { t.classList.add('out'); setTimeout(() => { t.remove(); if (!box.children.length) box.hidePopover(); }, 300); }, bad ? 7000 : 3500);
}

/* ---- side ---- */
function drawNav() {
  const n = f => S.downloads.filter(d => match(d, f)).length;
  const item = (f, name, ic, t) => h('button', {'aria-current': String(filter === f), title: name, style: t ? {'--tint': t} : {},
    onclick: () => { filter = f; draw(); }}, icon(ic), h('span', {}, name), h('i', {}, n(f) || ''));
  const q = S.settings.queues;
  const sig = JSON.stringify([filter, ['all', 'active', 'done', 'failed', ...CATS, ...q.map(x => 'q:' + x.name)].map(n), q.map(x => x.name)]);
  if ($('nav').dataset.sig === sig) return;
  $('nav').dataset.sig = sig;
  const had = document.activeElement?.closest('#nav') && document.activeElement.title;
  $('nav').replaceChildren(
    item('all', 'All downloads', 'all'), item('active', 'In progress', 'active'), item('done', 'Finished', 'done'), item('failed', 'Failed', 'failed'),
    h('h3', {}, 'Types'), ...CATS.map(c => item(c, c, c, tint(c))),
    ...(q.length > 1 ? [h('h3', {}, 'Queues'), ...q.map(x => item('q:' + x.name, x.name, 'clock'))] : []));
  if (had) [...$('nav').querySelectorAll('button')].find(b => b.title === had)?.focus();
}
function match(d, f) {
  if (f === 'all') return true;
  if (f === 'active') return running(d) || d.status === 'queued' || d.status === 'paused';
  if (f === 'done') return d.status === 'completed';
  if (f === 'failed') return d.status === 'failed';
  if (f.startsWith('q:')) return d.queue === f.slice(2);
  return d.category === f;
}

/* ---- top ---- */
function drawTop() {
  const [n, u] = size(S.speed).split(' ');
  $('speed').textContent = S.speed ? n : '0';
  $('unit').textContent = S.speed ? u + '/s' : 'KB/s';
  const a = S.downloads.filter(running).length, q = S.downloads.filter(d => d.status === 'queued').length;
  const conns = S.downloads.reduce((s, d) => s + (d.active || 0), 0);
  $('summary').textContent = a ? `${a} downloading over ${conns} connection${conns === 1 ? '' : 's'}${q ? `, ${q} waiting` : ''}` : q ? `${q} waiting for ${scheduled() ? 'the schedule' : 'a free place'}` : 'Ready';
  document.title = a ? `${n} ${u}/s · Detect & Download` : 'Detect & Download';
  const s = S.settings;
  limitBtn.classList.toggle('on', s.speedLimit > 0);
  limitBtn.title = s.speedLimit ? `Speed limit: ${size(s.speedLimit)}/s` : 'Speed limit: off';
  if (document.activeElement !== doneSel) doneSel.value = s.whenDone;
}
const scheduled = () => S.settings.queues.some(q => q.scheduled);
let limitBtn, doneSel;
function buildTop() {
  $('actions').replaceChildren(
    h('button.btn', {title: 'Add many links', onclick: batch}, icon('batch'), h('span', {}, 'Batch')),
    h('button.btn', {title: 'Collect files from a page', onclick: grab}, icon('grab'), h('span', {}, 'Site grabber')),
    h('button.btn.main', {title: 'Add a download (Ctrl+V)', onclick: () => add()}, icon('plus'), h('span', {}, 'Add download')));
  limitBtn = h('button.icon', {'aria-label': 'Speed limit', onclick: limit}, icon('gauge'));
  doneSel = h('select', {title: 'When all downloads are finished', 'aria-label': 'When all downloads are finished', onchange: e => save({whenDone: e.target.value})},
    h('option', {value: ''}, 'When done: stay on'), h('option', {value: 'sleep'}, 'When done: sleep'), h('option', {value: 'shutdown'}, 'When done: shut down'));
  $('tools').replaceChildren(doneSel, limitBtn,
    h('button.icon', {title: 'Resume all', 'aria-label': 'Resume all', onclick: () => act(() => api('all', {action: 'resume'}))}, icon('play')),
    h('button.icon', {title: 'Pause all', 'aria-label': 'Pause all', onclick: () => act(() => api('all', {action: 'pause'}))}, icon('pause')),
    h('button.icon', {title: 'Clear finished from the list', 'aria-label': 'Clear finished from the list', onclick: () => act(() => api('all', {action: 'remove'}), 'Cleared. Your files stay on the disk.')}, icon('done')),
    h('button.icon', {title: 'Theme', 'aria-label': 'Change theme', onclick: () => save({theme: document.documentElement.hasAttribute('data-dark') ? 'light' : 'dark'})}, icon('moon')),
    h('button.icon', {title: 'Settings', 'aria-label': 'Settings', onclick: () => settings()}, icon('settings')));
  $('author').replaceChildren(h('img', {src: 'img/author.png', alt: ''}), h('div', {}, h('b', {}, author.name), h('span', {}, 'Made this app')));
  $('author').onclick = about;
}
const save = part => act(async () => { S.settings = await api('settings', {...S.settings, ...part}); draw(); });

function drawBanner() {
  const t = S.tools, out = [];
  if (S.powerAt) {
    const left = Math.max(0, S.powerAt - Math.floor(Date.now() / 1000));
    out.push(h('div.note', {}, icon('power'), h('div', {}, `Everything is done. The computer will ${S.whenDone === 'sleep' ? 'sleep' : 'shut down'} in ${left} s.`),
      h('button.btn', {onclick: () => save({whenDone: ''})}, 'Stay on')));
  }
  if (t.installing) out.push(h('div.note', {}, icon('Video'), h('div', {}, `Installing the video tools: ${t.step} ${t.percent}%`, h('div.meter', {}, h('i', {style: {width: t.percent + '%'}})))));
  else if (t.error) out.push(h('div.note', {}, icon('failed'), h('div', {}, t.error), h('button.btn', {onclick: installTools}, 'Try again')));
  else if (!t.ytdlp || !t.ffmpeg) out.push(h('div.note', {}, icon('Video'),
    h('div', {}, t.ytdlp ? t.hint || 'FFmpeg is missing, so separate sound and picture can’t be joined.' : 'Install the video tools once to download from video pages in the highest quality.'),
    (!t.ytdlp || !t.hint) && h('button.btn', {onclick: installTools}, 'Install')));
  const sig = out.map(x => x.textContent).join();
  if ($('banner').dataset.sig !== sig) { $('banner').dataset.sig = sig; $('banner').replaceChildren(...out); }
}
const installTools = () => act(() => api('tools'));

/* ---- list ---- */
function build(d) {
  const r = {};
  r.ring = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  r.ring.setAttribute('viewBox', '0 0 40 40');
  r.ring.setAttribute('class', 'ring');
  r.c = document.createElementNS('http://www.w3.org/2000/svg', 'circle');
  for (const [k, v] of Object.entries({cx: 20, cy: 20, r: 18.5, pathLength: 100})) r.c.setAttribute(k, v);
  r.ring.append(r.c);
  r.tile = h('div.tile');
  r.name = h('div.name'); r.meta = h('div.meta'); r.map = h('div.map'); r.acts = h('div.acts');
  r.el = h('div.row.new', {tabIndex: 0, role: 'group', onclick: e => { if (!e.target.closest('button')) { selected = selected === d.id ? null : d.id; draw(); } },
    ondblclick: () => rows.get(d.id)?.d.path && open(d.id), onkeydown: e => {
      if (e.target !== r.el) return;
      if (e.key === 'Enter') { selected = d.id; draw(); }
      if (e.key === 'Delete') remove(rows.get(d.id).d);
      if (e.key === ' ') { e.preventDefault(); toggle(rows.get(d.id).d); }
    }}, r.tile, h('div', {style: {'min-width': 0}}, r.name, r.meta, r.map), r.acts);
  setTimeout(() => r.el.classList.remove('new'), 600);
  return r;
}
const doIt = (d, action, arg) => act(() => api('do', {id: d.id, action, arg}));
const open = (id, folder) => act(() => api('open', {id, folder: !!folder}));
const toggle = d => d.status === 'completed' ? open(d.id) : doIt(d, running(d) || d.status === 'queued' ? 'pause' : 'resume');

function segs(d) {
  if (d.live?.length && d.size > 0) return d.live.map(s => [s.start / d.size * 100, (s.pos - s.start) / d.size * 100, s.pos < s.end && d.status === 'downloading']);
  return [[0, percent(d), d.status === 'downloading']];
}
function paintMap(el, d) {
  const list = segs(d);
  while (el.children.length > list.length) el.lastChild.remove();
  while (el.children.length < list.length) el.append(h('i'));
  list.forEach(([l, w, live], i) => {
    const b = el.children[i];
    b.style.left = l + '%'; b.style.width = w + '%';
    b.className = live ? 'live' : '';
  });
}
function paint(r, d) {
  r.d = d;
  const state = d.status;
  r.el.classList.remove('queued', 'downloading', 'processing', 'paused', 'completed', 'failed');
  r.el.classList.add(state);
  r.el.style.setProperty('--tint', tint(d.category));
  r.el.setAttribute('aria-selected', String(selected === d.id));
  r.el.setAttribute('aria-label', `${d.name}, ${state}`);
  const look = d.category + state;
  if (r.look !== look) {
    r.look = look;
    r.tile.replaceChildren(icon(CATS.includes(d.category) ? d.category : 'Other'), r.ring);
    const b = (name, ic, f) => h('button.icon', {title: name, 'aria-label': `${name}: ${d.name}`, onclick: f}, icon(ic));
    r.acts.replaceChildren(...{
      completed: [b('Open', 'open', () => open(d.id)), b('Show in folder', 'folder', () => open(d.id, true))],
      failed: [b('Try again', 'redo', () => doIt(d, 'resume')), b('Refresh link', 'link', () => refresh(d))],
      paused: [b('Resume', 'play', () => doIt(d, 'resume'))],
      queued: [b('Start now', 'play', () => doIt(d, 'start')), b('Earlier', 'up', () => doIt(d, 'up')), b('Pause', 'pause', () => doIt(d, 'pause'))],
    }[state] || [b('Pause', 'pause', () => doIt(d, 'pause'))], b('Remove', 'trash', () => remove(r.d)));
  }
  r.name.textContent = d.name; r.name.title = d.name;
  r.ring.style.display = state === 'completed' || state === 'queued' ? 'none' : '';
  r.c.style.strokeDashoffset = state === 'processing' ? 70 : 100 - percent(d);
  const m = {
    downloading: () => [h('b', {}, size(d.speed) + '/s'), `${size(d.done)} of ${size(d.size)}`, time(d.eta), d.note],
    processing: () => ['Finishing…'],
    paused: () => ['Paused', d.done ? `${size(d.done)} of ${size(d.size)}` : ''],
    queued: () => ['Waiting', d.size > 0 && size(d.size)],
    completed: () => [size(d.size), d.verified && h('span.good', {}, 'Checksum matches'), new Date(d.finished).toLocaleString([], {dateStyle: 'medium', timeStyle: 'short'})],
    failed: () => [h('span.bad', {}, d.error)],
  }[state]();
  const from = host(d.pageUrl || d.url);
  const list = [...m, state !== 'failed' && from].filter(Boolean).map(x => typeof x === 'string' ? h('span', {}, x) : x);
  const sig = list.map(x => x.textContent).join('|');
  if (r.sig !== sig) { r.sig = sig; r.meta.replaceChildren(...list); }
  r.map.hidden = state === 'completed' || (state === 'queued' && !d.done);
  r.map.classList.toggle('busy', state === 'processing' || (state === 'downloading' && !(d.size > 0)));
  if (!r.map.hidden) paintMap(r.map, d);
}

function draw() {
  if (!S) return;
  const st = S.settings;
  document.documentElement.toggleAttribute('data-dark', st.theme === 'dark' || (st.theme === 'auto' && matchMedia('(prefers-color-scheme:dark)').matches));
  drawNav(); drawTop(); drawBanner();
  const rank = d => running(d) ? 0 : d.status === 'queued' ? 1 : d.status === 'completed' ? 3 : 2;
  const q = query.toLowerCase();
  const list = S.downloads.filter(d => match(d, filter) && (!q || (d.name + ' ' + d.url + ' ' + (d.pageUrl || '')).toLowerCase().includes(q)))
    .sort((a, b) => rank(a) - rank(b) || (rank(a) === 1 ? a.order - b.order : rank(a) === 3 ? new Date(b.finished) - new Date(a.finished) : b.order - a.order));
  const box = $('list');
  if (!list.length) {
    if (!box.querySelector('.empty') || box.dataset.why !== filter + q) { box.dataset.why = filter + q; box.replaceChildren(empty(!S.downloads.length)); }
    rows.clear();
  } else {
    box.querySelector('.empty')?.remove();
    const keep = new Set(list.map(d => d.id));
    for (const [id, r] of rows) if (!keep.has(id)) { r.el.remove(); rows.delete(id); }
    list.forEach((d, i) => {
      let r = rows.get(d.id);
      if (!r) rows.set(d.id, r = build(d));
      paint(r, d);
      if (box.children[i] !== r.el) box.insertBefore(r.el, box.children[i] || null);
    });
  }
  for (const d of S.downloads) {
    const was = seen.get(d.id);
    if (was && was !== d.status) {
      const r = rows.get(d.id);
      if (d.status === 'completed') {
        r?.el.classList.add('pop');
        const b = r?.tile.getBoundingClientRect();
        celebrate(b ? b.x + 23 : innerWidth / 2, b ? b.y + 23 : 200);
        toast(`${d.name} is ready`);
      } else if (d.status === 'failed') toast(`${d.name}: ${d.error}`, true);
    }
    seen.set(d.id, d.status);
  }
  drawDetail();
  if (!S.unlocked) gate(); else $('gate')?.close();
}
function empty(first) {
  if (!first) return h('div.empty', {}, h('h2', {}, 'Nothing here'), h('p', {}, query ? 'No download matches your search.' : 'No download is in this group right now.'));
  const spots = [['Video', '62%', '16%', .55], ['Music', '74%', '58%', 1.25], ['Documents', '28%', '70%', 2.05], ['Images', '14%', '26%', 3.05]];
  return h('div.empty', {}, h('div.radar', {}, ...spots.map(([c, l, t, w]) => h('span', {style: {left: l, top: t, '--t': tint(c), '--w': w + 's'}}, icon(c)))),
    h('h2', {}, 'Ready for your first download'),
    h('p', {}, 'Paste a link anywhere in this window, drop one on it, or let the Chrome extension find videos while you browse.'),
    h('div.stack', {}, h('button.btn.main', {onclick: () => add()}, icon('plus'), 'Add download'), h('button.btn', {onclick: extension}, icon('chrome'), 'Set up Chrome')));
}

/* ---- detail ---- */
function drawDetail() {
  const el = $('detail'), d = S.downloads.find(x => x.id === selected);
  $('app').classList.toggle('open', !!d);
  el.hidden = !d;
  if (!d) { el.dataset.id = ''; return; }
  const look = d.id + d.status;
  if (el.dataset.id !== look) {
    el.dataset.id = look;
    const b = (t, ic, f, c = '') => h('button.btn' + c, {onclick: f}, icon(ic), t);
    el.replaceChildren(h('header', {}, h('h2'), h('button.icon', {'aria-label': 'Close details', onclick: () => { selected = null; draw(); }}, icon('close'))),
      h('div.grid', {role: 'img', 'aria-label': 'Which parts of the file are here'}, ...Array.from({length: 200}, () => h('i'))),
      h('div.small'), h('dl'),
      h('div.stack', {},
        d.status === 'completed' ? [b('Open', 'open', () => open(d.id), '.main'), b('Show in folder', 'folder', () => open(d.id, true)), b('Check file', 'shield', () => check(d))]
          : [running(d) || d.status === 'queued' ? b('Pause', 'pause', () => doIt(d, 'pause')) : b('Resume', 'play', () => doIt(d, 'resume'), '.main'), b('Limit speed', 'gauge', () => limit(d)), b('Refresh link', 'link', () => refresh(d))],
        b('Copy link', 'link', () => act(() => navigator.clipboard.writeText(d.url), 'Link copied')),
        b('Restart', 'redo', () => ask('Download it again from the start?', d.status === 'completed' ? 'The finished file stays where it is.' : 'The part that you have now is deleted.', 'Restart', () => doIt(d, 'restart'))),
        b('Remove', 'trash', () => remove(d), '.bad')));
  }
  el.style.setProperty('--tint', tint(d.category));
  el.querySelector('h2').textContent = d.name;
  const cells = el.querySelector('.grid').children, list = segs(d);
  for (let i = 0; i < 200; i++) {
    const at = i / 2;
    let c = d.status === 'completed' ? 'f' : '';
    if (!c) for (const [l, w, live] of list) {
      if (at >= l && at + .5 <= l + w) c = 'f';
      else if (live && at <= l + w && at + .5 > l + w) c = 'h';
    }
    if (cells[i].className !== c) cells[i].className = c;
  }
  el.querySelector('.small').textContent = d.status === 'downloading' ? `${d.active} connection${d.active === 1 ? '' : 's'} open. Bright squares are arriving now.` : d.error || '';
  const rowsOf = [['Status', d.status], ['Size', size(d.size)], ['Received', d.status === 'completed' ? '' : `${size(d.done)}${d.size > 0 ? ` (${percent(d).toFixed(1)}%)` : ''}`],
    ['Quality', d.note], ['Can resume', d.status === 'downloading' ? (d.resumable ? 'Yes' : 'No, this server starts over') : ''], ['Queue', S.settings.queues.length > 1 && d.queue],
    ['Speed limit', d.speedLimit ? size(d.speedLimit) + '/s' : ''], ['Checksum', d.verified ? 'Matches' : d.checksum ? 'Checked at the end' : ''], ['Folder', d.path ? d.path.replace(/[\\/][^\\/]*$/, '') : d.dir], ['From', host(d.pageUrl || d.url)]];
  el.querySelector('dl').replaceChildren(...rowsOf.filter(x => x[1]).flatMap(([k, v]) => [h('dt', {}, k), h('dd', {}, v)]));
}

/* ---- dialogs ---- */
function dialog(title, body, {id = '', wide} = {}) {
  const d = h('dialog', {id, onclose: () => d.remove(), 'aria-label': title});
  if (wide) d.style.width = `min(${wide}px,94vw)`;
  d.append(body(d));
  document.body.append(d);
  d.showModal();
  return d;
}
const top = (t, d) => h('div.top', {}, h('h2', {}, t), h('button.icon', {'aria-label': 'Close', onclick: () => d.close()}, icon('close')));
const field = (label, input, hint) => h('label.field', {}, h('span', {}, label), input, hint && h('em', {}, hint));
const sw = (label, name, on, hint) => h('label.switch', {}, h('input', {type: 'checkbox', name, checked: on, role: 'switch'}), h('span', {}, label, hint && h('em', {}, hint)));
const foot = (d, label, ic) => h('div.foot', {}, h('button.btn', {onclick: () => d.close()}, 'Cancel'), h('button.btn.main', {type: 'submit'}, icon(ic), label));
function form(title, make, submit, opt) {
  return dialog(title, d => h('form', {onsubmit: async e => {
    e.preventDefault();
    const b = e.target.querySelector('[type=submit]');
    b.disabled = true;
    try { await submit(e.target, d); d.close(); } catch (x) { toast(x.message, true); }
    b.disabled = false;
  }}, top(title, d), ...make(d)), opt);
}
function ask(title, text, yes, f) {
  form(title, d => [h('p', {style: {margin: 0}}, text), foot(d, yes, 'done')], f);
}
function speedOf(s) {
  const m = /^\s*([\d.]+)\s*([kmg]?)b?(\/s)?\s*$/i.exec(s || '0');
  if (!m) throw new Error('Write a speed like 500K or 2M.');
  return Math.round(+m[1] * {'': 1024, k: 1024, m: 1048576, g: 1073741824}[m[2].toLowerCase()]);
}
const speedText = n => !n ? '' : n % 1048576 === 0 ? n / 1048576 + 'M' : +(n / 1024).toFixed(1) + 'K';

function limit(d) {
  const one = d?.id && d;
  form(one ? 'Limit this download' : 'Speed limit', x => [
    h('div.chips', {}, ...[['No limit', ''], ['500 KB/s', '500K'], ['1 MB/s', '1M'], ['5 MB/s', '5M'], ['20 MB/s', '20M']].map(([t, v]) =>
      h('button.chip', {onclick: e => { e.target.form.speed.value = v; }}, t))),
    field('Speed', h('input', {name: 'speed', placeholder: 'No limit', value: speedText(one ? one.speedLimit : S.settings.speedLimit)}), 'For example 500K or 2M. Empty means no limit.'),
    foot(x, 'Apply', 'gauge')],
  async f => {
    const v = speedOf(f.speed.value);
    if (one) await api('do', {id: one.id, action: 'edit', arg: {speedLimit: v}});
    else S.settings = await api('settings', {...S.settings, speedLimit: v});
  });
}
function refresh(d) {
  form('Refresh link', x => [h('p', {style: {margin: 0}}, 'Some links stop working after a while. Get a new link for the same file, and the download goes on where it stopped.'),
    field('New link', h('input', {name: 'url', type: 'url', required: true, autofocus: true})), foot(x, 'Continue', 'link')],
  f => api('do', {id: d.id, action: 'url', arg: f.url.value.trim()}));
}
function check(d) {
  form('Check the file', x => [field('Checksum', h('input', {name: 'sum', required: true, autofocus: true, placeholder: 'Paste MD5, SHA-1, SHA-256 or SHA-512'}), 'The site you got the file from often shows it.'), foot(x, 'Check', 'shield')],
    async f => { await api('do', {id: d.id, action: 'edit', arg: {checksum: f.sum.value}}); toast('The checksum matches. The file is complete and unchanged.'); });
}
function remove(d) {
  form('Remove this download?', x => [h('p', {style: {margin: 0}}, d.name),
    d.status === 'completed' && sw('Also delete the file from the disk', 'file', false), foot(x, 'Remove', 'trash')],
  f => api('do', {id: d.id, action: f.file?.checked ? 'delete' : 'remove'}));
}
const folderField = (name, value, hint) => {
  const i = h('input', {name, value, placeholder: 'Choose by file type'});
  return field('Folder', h('div.with', {}, i, h('button.btn', {onclick: () => act(async () => { const r = await api('browse'); if (r.path) i.value = r.path; })}, icon('folder'), 'Browse')), hint);
};

function add(url = '', kind = '') {
  let probe = 0, info = null;
  const found = h('div.found', {hidden: true}), quality = h('fieldset', {hidden: true, style: {border: 0, padding: 0, margin: 0}});
  form('Add download', d => {
    const link = h('input', {name: 'url', required: true, autofocus: true, value: url, placeholder: 'https://', autocomplete: 'off', spellcheck: false});
    let timer;
    const look = async () => {
      const v = link.value.trim(), page = d.querySelector('[name=page]').checked, n = ++probe;
      info = null; quality.hidden = true;
      if (!/^(https?|ftp):\/\/\S+\.\S+|^http:\/\/(localhost|127)/.test(v)) { found.hidden = true; return; }
      found.hidden = false; found.className = 'found wait';
      found.replaceChildren(h('span', {}, page ? 'Looking for the video…' : 'Checking the link…'));
      try {
        const f = d.querySelector('form');
        const r = await api('probe', {url: v, kind: page ? 'site' : '', user: f.user.value, password: f.password.value, headers: heads(f.headers.value)});
        if (n !== probe) return;
        info = r;
        found.className = 'found';
        const html = r.type === 'text/html';
        found.replaceChildren(...(r.thumbnail?.startsWith('https:') ? [h('img', {src: r.thumbnail, alt: ''})] : [icon(html ? 'link' : r.heights ? 'Video' : 'done')]),
          h('div', {}, h('b', {}, r.name), h('div.small', {}, html ? 'This is a web page. If it shows a video, turn on Video page above.'
            : r.heights ? (r.duration ? `${Math.floor(r.duration / 60)}:${String(r.duration % 60).padStart(2, '0')}` : 'Video stream') : size(r.size) + (r.resumable ? ', can resume' : ''))));
        if (r.heights) {
          quality.hidden = false;
          const chip = (t, v, on) => h('label.chip', {}, h('input', {type: 'radio', name: 'quality', value: v, checked: on}), t);
          quality.replaceChildren(h('legend', {}, 'Quality'), h('div.chips', {style: {'margin-top': '7px'}},
            chip(r.heights[0] ? `Highest (${r.heights[0]}p)` : 'Highest', '0', true), ...r.heights.slice(1).map(x => chip(x + 'p', x)), chip('Sound only', 'audio')));
        }
      } catch (e) {
        if (n !== probe) return;
        found.className = 'found bad';
        found.replaceChildren(icon('failed'), h('span', {}, e.message));
      }
    };
    link.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(look, 500); });
    if (url) setTimeout(look);
    return [field('Link', link),
      h('label.switch', {}, h('input', {type: 'checkbox', role: 'switch', name: 'page', checked: kind === 'site', onchange: look}), h('span', {}, 'Video page', h('em', {}, 'Find the video on this page and get it in the quality you choose'))),
      found, quality,
      h('details', {}, h('summary', {}, 'More options'), h('div', {},
        h('div.two', {}, field('File name', h('input', {name: 'name', placeholder: 'Automatic'})), field('Queue', h('select', {name: 'queue'}, ...S.settings.queues.map(q => h('option', {}, q.name))))),
        folderField('dir', ''),
        h('div.two', {}, field('Connections', h('input', {name: 'connections', type: 'number', min: 1, max: 32, value: S.settings.connections})), field('Speed limit', h('input', {name: 'speed', placeholder: 'No limit'}))),
        field('Checksum', h('input', {name: 'checksum', placeholder: 'MD5, SHA-1, SHA-256 or SHA-512'})),
        h('div.two', {}, field('User name', h('input', {name: 'user', autocomplete: 'off'})), field('Password', h('input', {name: 'password', type: 'password', autocomplete: 'new-password'}))),
        field('Extra headers', h('input', {name: 'headers', placeholder: 'Referer: https://example.com'})),
        sw('Also get subtitles', 'subs', false, 'For video pages'), sw('Add without starting', 'paused', false))),
      foot(d, 'Download', 'get')];
  }, async f => {
    const q = f.querySelector('[name=quality]:checked')?.value;
    const body = {url: f.url.value.trim(), kind: f.page.checked ? 'site' : '', name: f.name.value || '', dir: f.dir.value.trim(), queue: f.queue.value, connections: +f.connections.value, speedLimit: f.speed.value ? speedOf(f.speed.value) : 0,
      checksum: f.checksum.value, user: f.user.value, password: f.password.value, headers: heads(f.headers.value), subtitles: f.subs.checked, paused: f.paused.checked, height: +q || 0, audioOnly: q === 'audio'};
    body.name = f.elements.name.value.trim();
    try { await api('add', body); } catch (e) {
      if (!e.duplicate) throw e;
      ask('Download it again?', 'This link is in your list already.', 'Download again', () => api('add', {...body, allowDuplicate: true}));
    }
  });
}
const heads = s => { const i = s.indexOf(':'); return i > 0 ? {[s.slice(0, i).trim()]: s.slice(i + 1).trim()} : {}; };

function batch(text = '') {
  form('Add many links', d => [
    field('Links, one on each line', h('textarea', {name: 'urls', required: true, autofocus: true, value: typeof text === 'string' ? text : '', placeholder: 'https://example.com/photo[001-100].jpg\nhttps://example.com/part[a-f].zip', spellcheck: false}),
      '[001-100] and [a-f] are filled in for you.'),
    folderField('dir', ''), h('div.two', {}, field('Queue', h('select', {name: 'queue'}, ...S.settings.queues.map(q => h('option', {}, q.name)))), field('Connections for each file', h('input', {name: 'connections', type: 'number', min: 1, max: 32, value: S.settings.connections}))),
    foot(d, 'Add all', 'batch')],
  async f => added(await api('batch', {urls: f.urls.value.split(/\s+/).filter(Boolean), dir: f.dir.value.trim(), queue: f.queue.value, connections: +f.connections.value})));
}
const added = r => toast(`Added ${r.added} download${r.added === 1 ? '' : 's'}${r.skipped ? `. ${r.skipped} were in the list already or not valid` : ''}`);

function grab() {
  let links = null;
  const box = h('div');
  form('Site grabber', d => {
    const go = h('button.btn', {onclick: async () => {
      const f = d.querySelector('form');
      if (!f.url.reportValidity()) return;
      go.disabled = true;
      box.replaceChildren(h('div.found.wait', {}, h('span', {}, 'Reading the pages…')));
      try {
        const r = await api('grab', {url: f.url.value, types: f.types.value.split(/[\s,]+/), depth: +f.depth.value, sameHost: f.same.checked});
        links = r.links;
        box.replaceChildren(h('div.small', {style: {margin: '0 0 6px'}}, `${links.length} file${links.length === 1 ? '' : 's'} on ${r.pages} page${r.pages === 1 ? '' : 's'}`),
          links.length ? h('div.links', {}, ...links.map((l, i) => h('label', {title: l.url, style: {'--tint': tint(l.category)}}, h('input', {type: 'checkbox', checked: true, value: i}), icon(l.category), h('span', {}, l.name)))) : '');
      } catch (e) { box.replaceChildren(h('div.found.bad', {}, icon('failed'), e.message)); }
      go.disabled = false;
    }}, icon('search'), 'Find files');
    return [field('Page', h('input', {name: 'url', type: 'url', required: true, autofocus: true, placeholder: 'https://'})),
      h('div.two', {}, field('File types', h('input', {name: 'types', placeholder: 'jpg png pdf zip'}), 'Empty finds all common files.'),
        field('Follow links', h('select', {name: 'depth'}, h('option', {value: 0}, 'This page only'), h('option', {value: 1}, '1 page deep'), h('option', {value: 2}, '2 pages deep'), h('option', {value: 3}, '3 pages deep')))),
      sw('Stay on this site', 'same', true), h('div', {}, go), box, foot(d, 'Download selected', 'get')];
  }, async f => {
    const urls = [...f.querySelectorAll('.links input:checked')].map(i => links[i.value].url);
    if (!urls.length) throw new Error('Find files first, then choose at least one.');
    added(await api('batch', {urls, pageUrl: f.url.value}));
  });
}

function settings(tab = 'Downloads') {
  const s = structuredClone(S.settings);
  const pages = {
    Downloads: () => [folderField('dir', s.dir), sw('Sort into folders by type', 'byCategory', s.byCategory, 'Video, Music, Documents and so on'),
      h('div.two', {}, field('Connections for each file', h('input', {name: 'connections', type: 'number', min: 1, max: 32, value: s.connections}), '16 suits most servers.'), field('Tries after an error', h('input', {name: 'retries', type: 'number', min: 0, max: 100, value: s.retries}))),
      sw('Show a notification when a download ends', 'notify', s.notify), sw('Scan finished files with Microsoft Defender', 'scan', s.scan, 'Windows only'), sw('Start with Windows', 'autoStart', s.autoStart, 'Waits in the tray')],
    Queues: () => { const box = h('div', {style: {display: 'grid', gap: '12px'}});
      const show = () => box.replaceChildren(...s.queues.map((q, i) => h('div.queue', {},
        h('div.two', {}, field('Name', h('input', {value: q.name, oninput: e => q.name = e.target.value})), field('Downloads at once', h('input', {type: 'number', min: 1, max: 50, value: q.maxConcurrent, oninput: e => q.maxConcurrent = +e.target.value}))),
        h('label.switch', {}, h('input', {type: 'checkbox', role: 'switch', checked: q.scheduled, onchange: e => { q.scheduled = e.target.checked; show(); }}), h('span', {}, 'Run on a schedule')),
        q.scheduled && h('div.two', {}, field('From', h('input', {type: 'time', value: q.start, oninput: e => q.start = e.target.value})), field('Until', h('input', {type: 'time', value: q.stop, oninput: e => q.stop = e.target.value}))),
        q.scheduled && h('div.chips', {}, ...['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'].map((n, k) => h('label.chip', {}, h('input', {type: 'checkbox', checked: !q.days?.length || q.days.includes(k), onchange: e => {
          const on = [...e.target.closest('.chips').querySelectorAll('input')].flatMap((x, j) => x.checked ? [j] : []);
          q.days = on.length === 7 ? [] : on;
        }}), n))),
        s.queues.length > 1 && h('div', {}, h('button.btn.bad', {onclick: () => { s.queues.splice(i, 1); show(); }}, icon('trash'), 'Delete queue')))),
        h('div', {}, h('button.btn', {onclick: () => { s.queues.push({name: `Queue ${s.queues.length + 1}`, maxConcurrent: 2, scheduled: false, start: '23:00', stop: '07:00', days: []}); show(); }}, icon('plus'), 'Add queue')));
      show(); return [box]; },
    Network: () => [h('div.two', {}, field('Speed limit for everything', h('input', {name: 'speedLimit', value: speedText(s.speedLimit), placeholder: 'No limit'}), 'For example 500K or 2M'), field('Proxy', h('input', {name: 'proxy', value: s.proxy, placeholder: 'http://host:port'}), 'http or socks5. Write none for no proxy at all.')),
      h('div.two', {}, field('Data cap (MB)', h('input', {name: 'quotaMB', type: 'number', min: 0, value: s.quotaMB}), '0 means no cap.'), field('For each period of (hours)', h('input', {name: 'quotaHours', type: 'number', min: 1, value: s.quotaHours}))),
      field('Browser name sent to servers', h('input', {name: 'userAgent', value: s.userAgent}))],
    Video: () => { const t = S.tools; return [h('p', {style: {margin: 0}}, 'Video pages need three free programs: yt-dlp finds the video, Deno helps it on some sites, and FFmpeg joins sound and picture. They come from their official GitHub pages, and each file is checked before use.'),
      h('dl', {}, ...[['yt-dlp', t.ytdlp], ['Deno', t.deno], ['FFmpeg', t.ffmpeg]].flatMap(([n, p]) => [h('dt', {}, n), h('dd', {}, p || 'Not installed')])),
      t.hint && h('p.small', {style: {margin: 0}}, t.hint),
      h('div', {}, h('button.btn', {onclick: installTools}, icon('get'), t.ytdlp ? 'Update video tools' : 'Install video tools')), h('p.small', {style: {margin: 0}}, 'If a site stops working, update first: sites change often. DRM-protected video, such as Netflix, can’t be downloaded.')]; },
    Browser: () => [...chromeSteps(), field('Other extension IDs', h('input', {name: 'extensionIds', value: s.extensionIds}), 'Only if you publish your own build of the extension.')],
    Look: () => [field('Theme', h('select', {name: 'theme'}, ...[['auto', 'Same as the system'], ['light', 'Light'], ['dark', 'Dark']].map(([v, t]) => h('option', {value: v, selected: s.theme === v}, t))))],
  };
  const read = f => {
    for (const e of f.elements) {
      if (!e.name) continue;
      if (e.name === 'speedLimit') s.speedLimit = speedOf(e.value);
      else s[e.name] = e.type === 'checkbox' ? e.checked : e.type === 'number' ? +e.value : e.value.trim();
    }
  };
  form('Settings', d => {
    const body = h('div', {style: {display: 'grid', gap: '16px', 'min-height': '290px', 'align-content': 'start'}});
    const tabs = h('div.tabs', {role: 'tablist'});
    const go = t => { tabs.replaceChildren(...Object.keys(pages).map(n => h('button', {role: 'tab', 'aria-selected': String(n === t), onclick: () => { try { read(d.querySelector('form')); go(n); } catch (e) { toast(e.message, true); } }}, n))); body.replaceChildren(...pages[t]()); };
    go(tab);
    return [tabs, body, foot(d, 'Save', 'done')];
  }, async f => { read(f); const x = S.settings; S.settings = await api('settings', {...s, whenDone: x.whenDone}); draw(); toast('Settings saved'); }, {wide: 680});
}
const chromeSteps = () => [h('ol', {style: {margin: 0, 'padding-left': '20px', display: 'grid', gap: '8px'}},
  h('li', {}, 'Press Show folder. The app puts the extension there.'), h('li', {}, 'In Chrome or Edge, open ', h('b', {}, 'chrome://extensions'), ' and turn on Developer mode.'),
  h('li', {}, 'Press Load unpacked and choose that folder.'), h('li', {}, 'Pin the extension. Its icon counts the videos on each page.')),
  h('div.with', {}, h('button.btn.main', {onclick: () => act(async () => { const r = await api('extension'); await navigator.clipboard.writeText(r.path).catch(() => {}); toast('Folder path copied: ' + r.path); })}, icon('folder'), 'Show folder'),
    h('button.btn', {onclick: () => act(() => navigator.clipboard.writeText('chrome://extensions'), 'Copied. Paste it in the address bar.')}, icon('chrome'), 'Copy chrome://extensions'))];
function extension() { dialog('Set up Chrome', d => h('div.body', {}, top('Set up Chrome', d), ...chromeSteps())); }

const face = () => h('div.face', {}, h('img', {src: 'img/author.png', alt: author.name}));
const link = u => act(() => api('link', {url: u}));
function about() {
  dialog('About', d => h('div.body', {style: {'justify-items': 'center', 'text-align': 'center'}}, h('div', {style: {'justify-self': 'end', height: 0}}, h('button.icon', {'aria-label': 'Close', onclick: () => d.close()}, icon('close'))), face(),
    h('div', {}, h('h2', {}, author.name), h('p', {style: {margin: '4px 0 0'}}, `Author of Detect & Download ${S.version}`)),
    h('div.stack', {style: {'justify-content': 'center'}}, h('button.btn.linkedin', {onclick: () => link(author.linkedin)}, icon('linkedin'), 'LinkedIn'), h('button.btn', {onclick: () => link(author.github)}, icon('github'), 'GitHub'), h('button.btn', {onclick: () => link(author.repo)}, icon('star'), 'Source code')),
    h('p.small', {style: {margin: 0}}, 'Free and open source under the MIT license.')), {wide: 430});
}
function gate() {
  if ($('gate')) return;
  let yes;
  const d = dialog('Follow to unlock', () => h('div.body', {}, face(), h('h2', {}, `Follow ${author.name} to unlock`),
    h('p', {}, 'Detect & Download is free. In return, please follow its author on LinkedIn.'),
    h('button.btn.linkedin', {autofocus: true, onclick: () => { link(author.linkedin); yes.disabled = false; }}, icon('linkedin'), 'Follow on LinkedIn'),
    yes = h('button.btn.main', {disabled: true, onclick: () => act(async () => { await api('unlock'); d.close(); celebrate(innerWidth / 2, innerHeight / 2, 160); }, 'Unlocked. Thank you!')}, icon('lock'), 'I’ve followed, unlock'),
    h('p.small', {}, 'This works on trust. LinkedIn doesn’t tell apps who follows whom, and this app doesn’t ask for your account.')), {id: 'gate'});
  d.addEventListener('cancel', e => e.preventDefault());
}

/* ---- paste, drop, keys ---- */
function take(text) {
  const urls = (text || '').match(/\b(?:https?|ftp):\/\/[^\s<>"']+/g) || [];
  if (urls.length > 1) batch(urls.join('\n'));
  else if (urls.length) add(urls[0]);
  return urls.length;
}
const busy = e => document.querySelector('dialog[open]') || e.target.closest?.('input,textarea');
document.addEventListener('paste', e => { if (!busy(e) && !take(e.clipboardData.getData('text'))) toast('The clipboard holds no link.', true); });
document.addEventListener('keydown', e => {
  if (busy(e)) return;
  if (e.key === 'Escape' && selected) { selected = null; draw(); }
  if (e.key === '/' || (e.ctrlKey && e.key === 'f')) { e.preventDefault(); $('search').focus(); }
  if (e.key === 'n' && !e.ctrlKey && !e.metaKey) { e.preventDefault(); add(); }
});
let depth = 0;
document.addEventListener('dragenter', () => { if (++depth && !document.querySelector('dialog[open]')) $('drop').classList.add('on'); });
document.addEventListener('dragleave', () => { if (!--depth) $('drop').classList.remove('on'); });
document.addEventListener('dragover', e => e.preventDefault());
document.addEventListener('drop', e => {
  e.preventDefault(); depth = 0; $('drop').classList.remove('on');
  if (!document.querySelector('dialog[open]')) take(e.dataTransfer.getData('text/uri-list') || e.dataTransfer.getData('text'));
});
$('search').addEventListener('input', e => { query = e.target.value; draw(); });

/* ---- start ---- */
author = await (await fetch('author.json')).json();
buildTop();
startWave($('wave'), () => S?.history || []);
const es = new EventSource('/api/events');
es.onmessage = e => { S = JSON.parse(e.data); for (const d of S.downloads) d.error = cap(d.error); draw(); };
es.onerror = () => { $('summary').textContent = 'The app is not running, or this window has expired. Open it again from the Start menu.'; };
