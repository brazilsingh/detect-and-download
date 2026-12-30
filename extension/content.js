// Puts a small Download button on videos.
(() => {
  if (window.__dnd) return;
  window.__dnd = true;
  let on = true, root, pill, panel, video, hide, dismissed = new WeakSet();
  const ask = m => new Promise((ok, no) => {
    try { chrome.runtime.sendMessage(m, r => chrome.runtime.lastError || !r ? no(new Error('Reload this page to use the button.')) : r.error ? no(Object.assign(new Error(r.error), r)) : ok(r.ok)); }
    catch { no(new Error('Reload this page to use the button.')); } // the extension was updated
  });
  chrome.storage.local.get().then(s => { on = s.button !== false && !(s.skip || []).includes(location.hostname); });
  chrome.storage.onChanged.addListener(c => { if (c.button) { on = c.button.newValue; if (!on) close(); } });

  const css = `:host{all:initial}*{box-sizing:border-box}
  .pill,.panel{position:fixed;z-index:2147483647;font:600 13px/1.35 "Segoe UI",system-ui,sans-serif;color:#e8f1f4}
  .pill{display:flex;align-items:center;border-radius:99px;background:#0f212df2;border:1px solid #2f5265;box-shadow:0 8px 26px #0009;animation:in .35s cubic-bezier(.3,1.5,.5,1)}
  @keyframes in{from{opacity:0;transform:translateY(-10px) scale(.9)}}
  button{all:unset;cursor:pointer;box-sizing:border-box}
  button:focus-visible{outline:2px solid #5fe0cf;outline-offset:2px;border-radius:99px}
  .go{display:flex;gap:8px;align-items:center;padding:6px 6px 6px 8px}
  .go img{width:22px;height:22px}.go:hover img{animation:hop .5s}
  @keyframes hop{40%{transform:translateY(4px)}}
  .x{padding:6px 11px 6px 5px;color:#9ab2be}.x:hover{color:#fff}
  .panel{color-scheme:dark;scrollbar-width:thin;width:290px;max-height:330px;overflow:auto;border-radius:18px;background:#0f212d;border:1px solid #2f5265;box-shadow:0 20px 60px #000b;padding:10px;animation:in .25s ease-out}
  .item{padding:9px 10px;border-radius:12px;background:#163040;margin-bottom:7px}
  .item b{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
  .item small{color:#9ab2be;font-weight:400;font-size:12px}
  .chips{display:flex;flex-wrap:wrap;gap:6px;margin-top:8px}
  .chips button{padding:5px 11px;border-radius:99px;border:1px solid #2f5265;transition:.2s}
  .chips button:hover{border-color:#9ab2be}
  .chips button:first-child{background:#ff7847;color:#2a0d02;border-color:transparent}
  .chips button[disabled]{opacity:.5;pointer-events:none}
  .msg{padding:8px 10px;font-weight:400}.msg.ok{color:#5fe0cf}.msg.bad{color:#ff9d94}
  @media(prefers-reduced-motion:reduce){*{animation:none!important}}`;
  const el = (t, p = {}, ...k) => { const e = Object.assign(document.createElement(t), p); e.append(...k.filter(Boolean)); return e; };

  function make() {
    const host = document.createElement('div');
    root = host.attachShadow({mode: 'closed'});
    root.append(el('style', {textContent: css}));
    (document.fullscreenElement || document.documentElement).append(host);
    document.addEventListener('fullscreenchange', () => (document.fullscreenElement && document.fullscreenElement.tagName !== 'VIDEO' ? document.fullscreenElement : document.documentElement).append(host));
  }
  function place() {
    if (!video || !pill) return;
    const r = video.getBoundingClientRect();
    if (!video.isConnected || r.width < 200 || r.height < 110 || r.bottom < 40 || r.top > innerHeight - 20) return close();
    const top = Math.max(8, r.top + 10), right = Math.max(8, innerWidth - r.right + 10);
    pill.style.top = top + 'px'; pill.style.right = right + 'px';
    if (panel) { panel.style.top = Math.min(top + 44, Math.max(8, innerHeight - 200)) + 'px'; panel.style.right = right + 'px'; }
  }
  function close() { pill?.remove(); panel?.remove(); pill = panel = video = null; }
  function show(v) {
    if (!on || dismissed.has(v)) return;
    const r = v.getBoundingClientRect();
    if (r.width < 200 || r.height < 110) return;
    clearTimeout(hide);
    if (video === v) return place();
    if (panel) return; // the person is choosing for another video
    close();
    if (!root) make();
    video = v;
    pill = el('div', {className: 'pill'},
      el('button', {className: 'go', title: 'Download this video', onclick: toggle}, el('img', {src: ICON, alt: ''}), 'Download'),
      el('button', {className: 'x', textContent: '✕', ariaLabel: 'Hide this button', onclick: () => { dismissed.add(v); close(); }}));
    for (const t of ['pointerenter', 'pointermove']) pill.addEventListener(t, () => clearTimeout(hide));
    root.append(pill);
    place();
  }
  const ICON = 'data:image/svg+xml,' + encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"><path d="M30 78a38 38 0 1 1 68 0" fill="none" stroke="#5fe0cf" stroke-width="8" stroke-linecap="round" opacity=".5"/><path d="M45 70a21 21 0 1 1 38 0" fill="none" stroke="#5fe0cf" stroke-width="8" stroke-linecap="round"/><path d="M64 56v38M46 79l18 18 18-18M40 113h48" fill="none" stroke="#ff7847" stroke-width="12" stroke-linecap="round" stroke-linejoin="round"/></svg>');

  const size = n => !(n > 0) ? '' : n < 1048576 ? Math.round(n / 1024) + ' KB' : n < 1073741824 ? (n / 1048576).toFixed(1) + ' MB' : (n / 1073741824).toFixed(2) + ' GB';
  async function toggle() {
    if (panel) { panel.remove(); panel = null; return; }
    panel = el('div', {className: 'panel'}, el('div', {className: 'msg', textContent: 'Looking for videos…'}));
    root.append(panel);
    place();
    const title = (navigator.mediaSession?.metadata?.title || document.title).trim(), page = location.href, p = panel, v = video;
    let list;
    try { list = await ask({do: 'media'}); } catch (e) { p.replaceChildren(el('div', {className: 'msg bad', textContent: e.message})); return; }
    const src = v.currentSrc || v.src;
    // The file that this video plays comes first, then streams, newest first.
    list.sort((a, b) => (b.url === src) - (a.url === src) || (b.kind === 'hls') - (a.kind === 'hls') || b.at - a.at);
    if (/^https?:/.test(src) && !list.some(m => m.url === src)) list.unshift({url: src, kind: 'file', type: ''});
    const send = (item, b) => async () => {
      b().forEach(x => x.disabled = true);
      try { await ask({do: 'send', item}); p.replaceChildren(el('div', {className: 'msg ok', textContent: 'Downloading. See the app for progress.'})); setTimeout(() => { if (panel === p) toggle(); }, 2200); }
      catch (e) { b().forEach(x => x.disabled = false); p.prepend(el('div', {className: 'msg bad', textContent: e.message})); }
    };
    const card = (name, note, picks) => {
      const chips = el('div', {className: 'chips'}), all = () => [...chips.children];
      const fill = l => chips.replaceChildren(...l.map(([t, item]) => el('button', {textContent: t, onclick: send({name: title, pageUrl: page, ...item}, all)})));
      fill(picks);
      return Object.assign(el('div', {className: 'item'}, el('b', {textContent: name, title: name}), el('small', {textContent: note}), chips), {fill});
    };
    const cards = list.filter(m => !m.drm).slice(0, 6).map(m => {
      if (m.kind === 'file') return card(title, [(m.type.split('/')[1] || 'video').toUpperCase(), size(m.size)].filter(Boolean).join(' · '), [['Download', {url: m.url, kind: 'file', name: ''}]]);
      const h = m.heights || [];
      return card(title, m.live ? 'Live now. Try again when it is over.' : 'Stream', [[h[0] ? `Highest (${h[0]}p)` : 'Highest quality', {url: m.url, kind: m.kind}], ...h.slice(1).map(x => [x + 'p', {url: m.url, kind: m.kind, height: x}]), ['Sound', {url: m.url, kind: m.kind, audioOnly: true}]]);
    });
    // When the page hides its files, the app's video tools read the page itself.
    const site = {url: page, kind: 'site', name: ''};
    const whole = card(title, 'From the page', [['Highest quality', site], ['1080p', {...site, height: 1080}], ['720p', {...site, height: 720}], ['Sound', {...site, audioOnly: true}]]);
    if (window === top) list.some(m => m.url === src || m.kind === 'hls') ? cards.push(whole) : cards.unshift(whole);
    if (list.some(m => m.drm)) cards.push(el('div', {className: 'msg', textContent: 'Part of this page is protected by DRM and can’t be downloaded.'}));
    if (panel === p) p.replaceChildren(...cards);
  }

  // Players often lay controls over the video, so look below the pointer.
  let last = 0;
  document.addEventListener('pointermove', e => {
    if (!on || e.timeStamp - last < 150) return;
    last = e.timeStamp;
    const v = [...document.querySelectorAll('video')].find(v => { const r = v.getBoundingClientRect(); return e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom; });
    if (v) show(v);
    else if (pill && !panel) { clearTimeout(hide); hide = setTimeout(close, 1200); }
  }, {passive: true, capture: true});
  document.addEventListener('playing', e => { if (e.target.tagName === 'VIDEO') { show(e.target); clearTimeout(hide); hide = setTimeout(() => { if (!panel) close(); }, 5000); } }, true);
  addEventListener('scroll', place, {passive: true, capture: true});
  addEventListener('resize', place);
})();
