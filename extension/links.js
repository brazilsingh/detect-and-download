import {extOf} from './common.js';
const $ = id => document.getElementById(id), id = +new URLSearchParams(location.search).get('tab');
const PAGES = ['', 'html', 'htm', 'php', 'asp', 'aspx', 'jsp'];
let links = [], files = false;
const ask = m => new Promise((ok, no) => chrome.runtime.sendMessage(m, r => r?.error ? no(new Error(r.error)) : ok(r?.ok)));
try {
  const tab = await chrome.tabs.get(id);
  $('from').textContent = tab.title;
  const [{result}] = await chrome.scripting.executeScript({target: {tabId: id}, func: () => [...document.querySelectorAll('a[href],img[src],video[src],audio[src],source[src]')].map(e => ({url: e.href || e.src, text: (e.innerText || e.alt || '').trim().slice(0, 150)}))});
  const seen = new Set();
  links = result.filter(l => /^(https?|ftp):/.test(l.url) && !seen.has(l.url = l.url.split('#')[0]) && seen.add(l.url)).map(l => ({...l, ext: extOf(l.url), page: tab.url}));
  files = links.some(l => !PAGES.includes(l.ext));
} catch { $('from').textContent = 'This page can’t be read. Go back to it, reload it and try again.'; }
function draw() {
  const q = $('q').value.toLowerCase();
  $('files').classList.toggle('main', files);
  $('list').replaceChildren(...links.filter(l => (!files || !PAGES.includes(l.ext)) && (l.url + ' ' + l.text).toLowerCase().includes(q)).map(l => {
    const r = document.createElement('label'), c = Object.assign(document.createElement('input'), {type: 'checkbox', checked: !!l.on, onchange: () => { l.on = c.checked; count(); }});
    r.className = 'row';
    const t = Object.assign(document.createElement('span'), {className: 'type', textContent: PAGES.includes(l.ext) ? 'page' : l.ext});
    const d = document.createElement('div');
    d.append(Object.assign(document.createElement('b'), {textContent: l.text || decodeURI(l.url).split('/').pop()}), Object.assign(document.createElement('span'), {className: 'soft', textContent: l.url}));
    r.append(c, t, d);
    return r;
  }));
  count();
}
const count = () => { const n = links.filter(l => l.on).length; $('n').textContent = `${n} selected`; $('go').disabled = !n; };
$('q').oninput = draw;
$('files').onclick = () => { files = !files; draw(); };
$('all').onclick = () => { const q = $('q').value.toLowerCase(); for (const l of links) if ((!files || !PAGES.includes(l.ext)) && (l.url + ' ' + l.text).toLowerCase().includes(q)) l.on = true; draw(); };
$('none').onclick = () => { for (const l of links) l.on = false; draw(); };
$('go').onclick = async () => {
  $('go').disabled = true;
  let n = 0;
  for (const l of links.filter(l => l.on)) {
    try { await ask({do: 'send', item: {url: l.url, pageUrl: l.page}}); l.on = false; n++; } catch (e) { draw(); $('n').textContent = e.message; return; }
  }
  draw(); $('n').textContent = `${n} sent to the app`;
};
draw();
