// Watches network traffic for media, takes over downloads, and talks to the app.
import {app, defaults, extOf, getSettings, hostOf, MEDIA_EXT} from './common.js';

/* ---- media found in each tab ---- */
// The browser stops this worker when it is idle, so the list lives in session storage.
const key = id => 'tab' + id;
const load = async id => (await chrome.storage.session.get(key(id)))[key(id)] || [];
let chain = Promise.resolve();
// change runs edits one after the other, so two requests can't overwrite each other.
function change(id, f) {
  chain = chain.then(async () => {
    const list = await load(id), next = f(list);
    if (!next) return;
    await chrome.storage.session.set({[key(id)]: next});
    const n = next.filter(m => !m.hidden).length;
    await chrome.action.setBadgeText({tabId: id, text: n ? String(n) : ''}).catch(() => {});
  }).catch(() => {});
  return chain;
}
chrome.action.setBadgeBackgroundColor({color: '#ff7847'});
chrome.action.setBadgeTextColor?.({color: '#2a0d02'});

const header = (d, n) => d.responseHeaders?.find(h => h.name.toLowerCase() === n)?.value || '';

function classify(url, type, size) {
  const ext = extOf(url);
  if (/mpegurl/i.test(type) || ext === 'm3u8') return 'hls';
  if (/dash\+xml/i.test(type) || ext === 'mpd') return 'site';
  if (['ts', 'm4s', 'aac', 'vtt', 'key'].includes(ext) || /mp2t|iso\.segment/i.test(type)) return ''; // pieces of a stream
  if (/^(video|audio)\//i.test(type) || (MEDIA_EXT.includes(ext) && !/^(text|image)\//i.test(type))) return size >= 0 && size < 100000 ? '' : 'file';
  return '';
}

chrome.webRequest.onHeadersReceived.addListener(d => {
  if (d.tabId < 0 || d.statusCode >= 300 || !/^https?:/.test(d.url) || hostOf(d.url) === '127.0.0.1' && /^\/(ext|api)\//.test(new URL(d.url).pathname)) return;
  const type = header(d, 'content-type').split(';')[0], total = /\/(\d+)$/.exec(header(d, 'content-range'))?.[1];
  const size = +(total ?? (header(d, 'content-length') || -1));
  const kind = classify(d.url, type, size);
  if (!kind) return;
  // YouTube and some others cut files into ranges by address; the page option gets those in full.
  if (/[?&](range|bytestart|sq)=/.test(d.url)) return;
  const url = d.url.split('#')[0];
  change(d.tabId, l => l.some(m => m.url === url) || l.length >= 60 ? null : [...l, {url, kind, type, size, at: Date.now(), page: d.documentUrl || d.initiator || ''}])
    .then(() => kind === 'hls' && inspect(d.tabId, url));
}, {urls: ['<all_urls>'], types: ['media', 'xmlhttprequest', 'object', 'other', 'main_frame', 'sub_frame']}, ['responseHeaders']);

// inspect reads a playlist to learn its qualities, and hides the single
// qualities that belong to it.
async function inspect(tab, url) {
  try {
    const text = await (await fetch(url, {credentials: 'include'})).text();
    if (!text.trimStart().startsWith('#EXTM3U')) return;
    const kids = [], heights = new Set();
    const lines = text.split('\n').map(x => x.trim());
    lines.forEach((l, i) => {
      if (l.startsWith('#EXT-X-STREAM-INF')) {
        const h = /RESOLUTION=\d+x(\d+)/.exec(l)?.[1], u = lines.slice(i + 1).find(x => x && x[0] !== '#');
        if (h) heights.add(+h);
        if (u) kids.push(new URL(u, url).href);
      }
      const u = /^#EXT-X-(?:I-FRAME-STREAM-INF|MEDIA):.*URI="([^"]+)"/.exec(l)?.[1];
      if (u) kids.push(new URL(u, url).href);
    });
    const drm = /METHOD=SAMPLE-AES|KEYFORMAT="(?!identity)/.test(text);
    const live = !kids.length && !text.includes('#EXT-X-ENDLIST');
    await change(tab, l => l.map(m => m.url === url ? {...m, heights: [...heights].sort((a, b) => b - a), kids, drm, live} : m)
      .map((m, _, all) => all.some(x => x.kids?.includes(m.url)) ? {...m, hidden: true} : m));
  } catch { /* the app can still try it */ }
}

const posts = new Map(); // downloads that answer a form can't be asked for again
chrome.webRequest.onBeforeRequest.addListener(d => {
  if (d.method !== 'GET') { posts.set(d.url, Date.now()); if (posts.size > 200) posts.delete(posts.keys().next().value); }
}, {urls: ['<all_urls>'], types: ['main_frame', 'sub_frame', 'other']});
// A new page starts a new list. A link that turns into a download does not.
chrome.webNavigation.onCommitted.addListener(d => { if (d.frameId === 0) change(d.tabId, () => []); });
chrome.tabs.onRemoved.addListener(id => { chain = chain.then(() => chrome.storage.session.remove(key(id))); });

/* ---- sending to the app ---- */
async function cookiesFor(url) {
  try {
    return (await chrome.cookies.getAll({url})).map(({name, value, domain, path, secure, hostOnly, expirationDate}) => ({name, value, domain, path, secure, hostOnly, expirationDate}));
  } catch { return []; }
}
async function send(item, probe) {
  const s = await getSettings();
  if (!/^(https?|ftp):/.test(item.url)) throw new Error('This address can’t be downloaded.');
  // Your sign-in goes along for plain files. For video pages it is your choice.
  const cookies = item.kind === 'site' && !s.pageLogin ? [] : await cookiesFor(item.url);
  return app(probe ? 'probe' : 'add', {url: item.url, kind: item.kind || '', name: item.name || '', pageUrl: item.pageUrl || '', height: item.height || 0,
    audioOnly: !!item.audioOnly, subtitles: !!item.subtitles, cookies, headers: {'User-Agent': navigator.userAgent}});
}
function flash(tab, ok) {
  if (tab == null) return;
  chrome.action.setBadgeText({tabId: tab, text: ok ? '✓' : '!'}).catch(() => {});
  setTimeout(() => change(tab, l => [...l]), 1800);
}
const notify = (title, message) => chrome.notifications.create({type: 'basic', iconUrl: 'icons/128.png', title, message});

/* ---- taking over the browser's downloads ---- */
chrome.downloads.onDeterminingFilename.addListener((item, suggest) => {
  takeOver(item).then(async taken => {
    // Cancel before answering: until then the browser can't finish the file.
    if (taken) await chrome.downloads.cancel(item.id).catch(() => {});
    suggest();
    if (taken) await chrome.downloads.erase({id: item.id});
  }, () => suggest());
  return true;
});
async function takeOver(item) {
  const s = await getSettings(), url = item.finalUrl || item.url;
  if (!s.capture || item.incognito || item.byExtensionId || !/^https?:/.test(url)) return false;
  if (posts.has(url) || posts.has(item.url)) return false;
  if (item.referrer && s.skip.includes(hostOf(item.referrer)) || s.skip.includes(hostOf(url))) return false;
  if (item.fileSize >= 0 && item.fileSize < s.minKB * 1024) return false;
  const q = {url, kind: 'file', name: item.filename.split(/[\\/]/).pop(), pageUrl: item.referrer};
  // The app tries the address first. If it does not get the same file, for
  // example because a link works only once, the browser keeps its download.
  const p = await send(q, true);
  if (item.fileSize > 0 && p.size !== item.fileSize) return false;
  if (p.type === 'text/html' && item.mime !== 'text/html') return false;
  await send(q);
  notify('Downloading', q.name);
  return true;
}

/* ---- right-click menu ---- */
chrome.runtime.onInstalled.addListener(async () => {
  await chrome.storage.local.set({...defaults, ...(await chrome.storage.local.get())});
  chrome.contextMenus.removeAll(() => {
    const add = (id, title, contexts) => chrome.contextMenus.create({id, title, contexts});
    add('link', 'Download this link', ['link']);
    add('src', 'Download this file', ['image', 'video', 'audio']);
    add('page', 'Download the video on this page', ['page', 'video']);
    add('all', 'Choose from all links on this page…', ['page', 'link']);
  });
});
chrome.contextMenus.onClicked.addListener(async (i, tab) => {
  try {
    if (i.menuItemId === 'all') return await chrome.tabs.create({url: `links.html?tab=${tab.id}`, index: tab.index + 1});
    const url = {link: i.linkUrl, src: i.srcUrl, page: i.pageUrl}[i.menuItemId];
    await send({url, kind: i.menuItemId === 'page' || /^blob:/.test(url) ? 'site' : '', ...(/^blob:/.test(url) ? {url: i.pageUrl} : {}), pageUrl: i.pageUrl});
    flash(tab?.id, true);
  } catch (e) { flash(tab?.id, false); notify('Not downloaded', e.message); }
});

/* ---- messages from the popup and the button on videos ---- */
chrome.runtime.onMessage.addListener((m, from, reply) => {
  if (from.id !== chrome.runtime.id) return;
  const tab = m.tab ?? from.tab?.id;
  ({
    media: async () => (await load(tab)).filter(x => !x.hidden),
    send: async () => { const r = await send(m.item); flash(tab, true); return r; },
    probe: () => send(m.item, true),
  })[m.do]?.().then(v => reply({ok: v}), e => reply({error: e.message, offline: e.offline, locked: e.locked}));
  return true;
});
