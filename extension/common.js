export const MEDIA_EXT = ['mp4', 'webm', 'mkv', 'mov', 'm4v', 'flv', 'avi', 'ogv', 'mp3', 'm4a', 'ogg', 'opus', 'wav', 'flac'];
export const defaults = {capture: true, button: true, pageLogin: false, minKB: 200, skip: []};
export const getSettings = async () => ({...defaults, ...(await chrome.storage.local.get())});
export const hostOf = u => { try { return new URL(u).hostname; } catch { return ''; } };
export const extOf = u => { try { return /\.([a-z0-9]{2,5})$/i.exec(new URL(u).pathname)?.[1].toLowerCase() || ''; } catch { return ''; } };
export function size(n) {
  if (!(n >= 0)) return '';
  let u = 0;
  while (n >= 1024 && u < 4) { n /= 1024; u++; }
  return (u && n < 100 ? n.toFixed(1) : Math.round(n)) + ' ' + ['B', 'KB', 'MB', 'GB', 'TB'][u];
}

// app calls the desktop app. It uses the first of five ports that is free.
let port = 0;
export async function app(path, body = {}) {
  const call = p => fetch(`http://127.0.0.1:${p}/ext/${path}`, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body)});
  let r;
  if (port) r = await call(port).catch(() => null);
  if (!r || r.status === 403 || r.status === 404) {
    port = 0;
    r = null;
    for (let p = 47610; p < 47615 && !port; p++) {
      try {
        const v = await (await fetch(`http://127.0.0.1:${p}/ext/ping`, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: '{}'})).json();
        if (v.app === 'detect-and-download') port = p;
      } catch { /* try the next one */ }
    }
    if (port) r = await call(port).catch(() => null);
  }
  if (!r) throw Object.assign(new Error('The Detect & Download app is not running.'), {offline: true});
  const v = await r.json();
  if (!r.ok) throw Object.assign(new Error(v.locked ? 'Follow the author on LinkedIn in the app to unlock it.' : v.error[0].toUpperCase() + v.error.slice(1)), {locked: v.locked});
  return v;
}
