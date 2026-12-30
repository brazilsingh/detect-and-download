import {app, getSettings, hostOf, size} from './common.js';
const $ = id => document.getElementById(id);
const el = (t, p = {}, ...k) => { const e = Object.assign(document.createElement(t), p); e.append(...k.flat().filter(Boolean)); return e; };
const ask = m => new Promise((ok, no) => chrome.runtime.sendMessage(m, r => r?.error ? no(Object.assign(new Error(r.error), r)) : ok(r?.ok)));
const [tab] = await chrome.tabs.query({active: true, currentWindow: true});
const web = /^https?:/.test(tab?.url || '');

const author = await (await fetch('author.json')).json();
$('author').textContent = author.name; $('li').href = author.linkedin;

function note(text, ...kids) { $('note').replaceChildren(text ? el('div', {className: 'note'}, text, kids.length && el('div', {}, kids)) : ''); }
function trouble(e) {
  if (e.offline) note('The desktop app does the downloading, and it is not running.', el('a', {className: 'btn main', href: 'detect-download:start', textContent: 'Start the app', onclick: () => setTimeout(refresh, 2500)}), ' ', el('a', {className: 'btn', href: author.repo + '/releases/latest', target: '_blank', textContent: 'Get the app'}));
  else if (e.locked) note(e.message, el('button', {className: 'btn main', textContent: 'Open the app', onclick: () => app('window')}));
  else note(e.message);
}

let n = 0;
function card(name, info, picks) {
  const chips = el('div', {className: 'chips'});
  const c = el('div', {className: 'card'}, el('b', {textContent: name, title: name}), el('span', {className: 'soft', textContent: info}), chips);
  c.style.setProperty('--n', n++);
  c.set = l => chips.replaceChildren(...l.map(([t, item]) => el('button', {textContent: t, onclick: async e => {
    if (typeof item === 'function') return item(e.target);
    e.target.disabled = true;
    try { await ask({do: 'send', tab: tab.id, item: {pageUrl: tab.url, ...item}}); e.target.textContent = 'Sent ✓'; refresh(); } catch (x) { e.target.disabled = false; trouble(x); }
  }})));
  c.set(picks);
  return c;
}
async function media() {
  const list = web ? await ask({do: 'media', tab: tab.id}) || [] : [];
  const cards = list.sort((a, b) => (b.kind !== 'file') - (a.kind !== 'file') || b.size - a.size).map(m => {
    if (m.drm) return card(tab.title, 'Protected by DRM, so it can’t be downloaded', []);
    if (m.kind === 'file') return card(decodeURIComponent(new URL(m.url).pathname.split('/').pop()) || tab.title, [m.type, size(m.size)].filter(Boolean).join(' · '), [['Download', {url: m.url, kind: 'file'}]]);
    const h = m.heights || [], q = {url: m.url, kind: m.kind, name: tab.title};
    return card(tab.title, m.live ? 'Live stream. Try again when it is over.' : 'Video stream', [[h[0] ? `Highest (${h[0]}p)` : 'Highest quality', q], ...h.slice(1).map(x => [x + 'p', {...q, height: x}]), ['Sound', {...q, audioOnly: true}]]);
  });
  if (web) {
    const q = {url: tab.url, kind: 'site'};
    const c = card(tab.title, 'Read the video from the page itself', [['Highest quality', q], ['All qualities…', async b => {
      b.disabled = true; b.textContent = 'Looking…';
      try { const r = await ask({do: 'probe', item: q}); c.set([[`Highest${r.heights?.[0] ? ` (${r.heights[0]}p)` : ''}`, q], ...(r.heights || []).slice(1).map(x => [x + 'p', {...q, height: x}]), ['Sound', {...q, audioOnly: true}]]); }
      catch (e) { b.disabled = false; b.textContent = 'All qualities…'; trouble(e); }
    }], ['Sound', {...q, audioOnly: true}]]);
    cards.push(c);
  }
  $('head').textContent = list.length ? `${list.length} found on this page` : 'On this page';
  $('media').replaceChildren(...(list.length ? [] : [el('div', {className: 'none soft'}, el('div', {className: 'radar'}), web ? 'No media file yet. Press play on the video, or read it from the page.' : 'Open a website to find its videos.')]), ...cards);
}

async function refresh() {
  try {
    const p = await app('ping'), s = await app('status');
    $('dot').className = 'dot on'; $('state').textContent = 'App is running';
    if (!p.unlocked) trouble({locked: true, message: 'Follow the author on LinkedIn in the app to unlock it.'}); else if ($('note').querySelector('[href^=detect]')) note('');
    const run = s.downloads.filter(d => d.status === 'downloading' || d.status === 'processing').slice(-3);
    $('now').replaceChildren(...run.map(d => { const i = el('i'); i.style.width = (d.size > 0 ? d.done / d.size * 100 : 5) + '%'; const c = el('div', {className: 'card'}, el('b', {textContent: d.name}), el('span', {className: 'soft', textContent: `${size(d.speed)}/s`}), el('div', {className: 'go'}, i)); c.style.animation = 'none'; return c; }));
  } catch (e) { $('dot').className = 'dot'; $('state').textContent = 'App is not running'; trouble(e); $('now').replaceChildren(); }
}
const s = await getSettings(), here = hostOf(tab?.url);
const sw = (text, on, f) => el('label', {className: 'switch'}, el('span', {}, text), el('input', {type: 'checkbox', checked: on, role: 'switch', onchange: e => f(e.target.checked)}));
$('opts').append(sw('Take over browser downloads', s.capture, v => chrome.storage.local.set({capture: v})), sw('Show the button on videos', s.button, v => chrome.storage.local.set({button: v})),
  sw('Use my sign-in for video pages', s.pageLogin, v => chrome.storage.local.set({pageLogin: v})),
  web && sw(`Work on ${here}`, !s.skip.includes(here), async v => { const x = await getSettings(); await chrome.storage.local.set({skip: v ? x.skip.filter(h => h !== here) : [...new Set([...x.skip, here])]}); }));
$('open').onclick = () => app('window').then(() => window.close(), trouble);
media(); refresh(); setInterval(refresh, 1500);
