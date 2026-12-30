// The icon set. Each one is drawn on a 24 by 24 grid with round 1.8 px lines.
const I = {
  all: '<path d="M4 7h16M4 12h16M4 17h10"/>',
  active: '<path d="M13 3 5 13.5h6L10 21l8-10.5h-6z"/>',
  done: '<circle cx="12" cy="12" r="8.5"/><path d="m8.2 12.3 2.6 2.6 5-5.4"/>',
  failed: '<path d="M12 4 3.5 19h17z"/><path d="M12 10v4M12 16.6v.1"/>',
  Video: '<rect x="3" y="5.5" width="13" height="13" rx="3"/><path d="m16 10.6 5-3v8.8l-5-3z"/>',
  Music: '<path d="M9 17.5V6l10-2v11.5"/><circle cx="6.5" cy="17.5" r="2.5"/><circle cx="16.5" cy="15.5" r="2.5"/>',
  Documents: '<path d="M6 3.5h8l4 4v13H6z"/><path d="M14 3.5v4h4M9 12h6M9 15.5h6"/>',
  Compressed: '<path d="M4 7.5 12 3.5l8 4v9l-8 4-8-4z"/><path d="m4 7.5 8 4 8-4M12 11.5v9"/>',
  Programs: '<rect x="3.5" y="4.5" width="17" height="15" rx="3"/><path d="M3.5 9h17M7 13l2.2 1.8L7 16.6M12 16.6h4"/>',
  Images: '<rect x="3.5" y="4.5" width="17" height="15" rx="3"/><circle cx="9" cy="10" r="1.6"/><path d="m4.5 17.5 5-4 3 2.4 3.2-3.4 4 4"/>',
  Other: '<path d="M6 3.5h8l4 4v13H6z"/><path d="M14 3.5v4h4"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  batch: '<rect x="8" y="3.5" width="12.5" height="12.5" rx="3"/><path d="M16 19.5a2 2 0 0 1-2 1H6.500a3 3 0 0 1-3-3V10a2 2 0 0 1 1-2M14.2 7v5.500M11.5 9.800h5.5"/>',
  grab: '<circle cx="12" cy="12" r="2"/><path d="M12 10V4M12 20v-6M10.2 13 5 16M19 8l-5.2 3M10.2 11 5 8M19 16l-5.2-3"/><circle cx="12" cy="12" r="8.5"/>',
  settings: '<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2.2"/><circle cx="9" cy="17" r="2.2"/>',
  pause: '<path d="M8.5 6v12M15.5 6v12"/>',
  play: '<path d="M8 5.5 18 12 8 18.500z"/>',
  folder: '<path d="M3.5 18.500v-13h6l2 2.500h9v10.500z"/>',
  open: '<path d="M13 4.500h6.500V11M19.5 4.5 11 13M17 14v5.500H4.500V7H10"/>',
  trash: '<path d="M4.5 7h15M9.5 7V4.500h5V7M6.5 7l1 13h9l1-13M10.5 11v5.500M13.5 11v5.5"/>',
  redo: '<path d="M19 12a7 7 0 1 1-2.2-5.100L19.5 9.500M19.5 4.500v5h-5"/>',
  link: '<path d="M10 14a4 4 0 0 0 5.7 0l3-3A4 4 0 0 0 13 5.300l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.700l1-1"/>',
  search: '<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4 4"/>',
  close: '<path d="m6 6 12 12M18 6 6 18"/>',
  get: '<path d="M12 4v10.5M7.5 10.5 12 15l4.5-4.5M4.5 19.5h15"/>',
  up: '<path d="m6 14 6-6 6 6"/>', down: '<path d="m6 10 6 6 6-6"/>',
  shield: '<path d="M12 3.5 5 6v5.500c0 4.5 3 7.5 7 9 4-1.5 7-4.5 7-9V6z"/><path d="m9 12 2.2 2.200L15.2 10"/>',
  clock: '<circle cx="12" cy="12" r="8.5"/><path d="M12 7v5l3.5 2"/>',
  gauge: '<path d="M4.5 17a8.5 8.5 0 1 1 15 0"/><path d="m12 14 4-5"/><circle cx="12" cy="14" r="1.3"/>',
  moon: '<path d="M19.5 14A8 8 0 1 1 10 4.500a6.5 6.5 0 0 0 9.5 9.500z"/>',
  power: '<path d="M12 4v8M7 6.800a8 8 0 1 0 10 0"/>',
  chrome: '<circle cx="12" cy="12" r="8.5"/><circle cx="12" cy="12" r="3.4"/><path d="M12 8.600h7.700M9 13.700l-3.9-6.600M15 13.700l-3.8 6.6"/>',
  lock: '<rect x="5" y="10.5" width="14" height="10" rx="3"/><path d="M8.5 10.500V8a3.5 3.5 0 0 1 7 0v2.5"/>',
  star: '<path d="m12 4 2.4 5 5.6.700-4.1 3.8 1.1 5.5-5-2.700L7 19l1.1-5.500L4 9.7 9.6 9z"/>',
  sound: '<path d="M4 10v4h3.500l4.5 4V6L7.5 10zM15.5 9.500a4 4 0 0 1 0 5M18 7a7.5 7.5 0 0 1 0 10"/>',
  linkedin: '<rect x="3.5" y="3.5" width="17" height="17" rx="4"/><path d="M8 10.500V16M8 7.700v.1M12 16v-5.500M12 13c0-3 4-3.4 4-.3V16"/>',
  github: '<path d="M9.5 20v-3c-3 .8-4-1-4.5-2M14.5 20v-3.500c0-1 0-1.5-.6-2 2.6-.300 4.8-1.4 4.8-5a4 4 0 0 0-1.1-2.8 3.6 3.6 0 0 0-.1-2.700s-.9-.3-3 1.100a10 10 0 0 0-5 0C7.4 3.7 6.5 4 6.5 4a3.6 3.6 0 0 0-.1 2.7 4 4 0 0 0-1.1 2.800c0 3.6 2.2 4.7 4.8 5-.6.5-.600 1.2-.600 2"/>',
};
const box = document.createElement('div');
box.hidden = true;
box.innerHTML = '<svg xmlns="http://www.w3.org/2000/svg">' + Object.entries(I).map(([k, v]) =>
  `<symbol id="i-${k}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${v}</symbol>`).join('') + '</svg>';
document.body.prepend(box);

const NS = 'http://www.w3.org/2000/svg';
export function icon(name) {
  const s = document.createElementNS(NS, 'svg'), u = document.createElementNS(NS, 'use');
  u.setAttribute('href', '#i-' + name);
  s.setAttribute('aria-hidden', 'true');
  s.append(u);
  return s;
}

// h builds an element. Text always goes in as text, so names from the web can't
// become markup.
export function h(tag, props = {}, ...kids) {
  const [t, ...cls] = tag.split('.');
  const e = document.createElement(t || 'div');
  if (cls.length) e.className = cls.join(' ');
  if (t === 'button') e.type = 'button';
  for (const [k, v] of Object.entries(props)) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'style') for (const [a, b] of Object.entries(v)) e.style.setProperty(a, b);
    else if (k in e && k !== 'list') e[k] = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  e.append(...kids.flat().filter(x => x != null && x !== false));
  return e;
}
