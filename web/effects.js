// Drawing that runs beside the page: the speed wave and the finish burst.
const still = matchMedia('(prefers-reduced-motion:reduce)');
const css = n => getComputedStyle(document.documentElement).getPropertyValue(n).trim();

// startWave draws the last minute of speed as a moving wave with sparks that
// ride faster the faster the downloads are.
export function startWave(c, data) {
  const g = c.getContext('2d');
  let shown = [], top = 1, last = 0;
  const sparks = Array.from({length: 46}, () => ({x: Math.random(), y: Math.random(), s: .3 + Math.random()}));
  const frame = t => {
    requestAnimationFrame(frame);
    if (document.hidden || t - last < (still.matches ? 500 : 30)) return;
    last = t;
    const r = devicePixelRatio, w = c.clientWidth, H = c.clientHeight;
    if (c.width !== Math.round(w * r) || c.height !== Math.round(H * r)) { c.width = Math.round(w * r); c.height = Math.round(H * r); }
    g.setTransform(r, 0, 0, r, 0, 0);
    g.clearRect(0, 0, w, H);
    const d = data(), n = 120, now = Array.from({length: n}, (_, i) => d[d.length - n + i] || 0);
    const peak = Math.max(...now, 1), speed = now[n - 1] / peak;
    top += (peak * 1.25 - top) * .12;
    shown = now.map((v, i) => (shown[i] ?? v) + (v - (shown[i] ?? v)) * .2);
    const idle = peak <= 1, x = i => i / (n - 1) * w;
    const y = i => H - 12 - (idle ? 0 : shown[i] / top) * (H - 46) - (still.matches ? 0 : Math.sin(i * .16 + t / 900) * (idle ? 5 : 2.2));
    const draw = (color, off, fill) => {
      g.beginPath();
      g.moveTo(0, y(0) + off);
      for (let i = 1; i < n; i++) g.quadraticCurveTo(x(i - 1), y(i - 1) + off, (x(i - 1) + x(i)) / 2, (y(i - 1) + y(i)) / 2 + off);
      g.lineTo(w, y(n - 1) + off);
      if (fill) {
        g.lineTo(w, H); g.lineTo(0, H);
        const f = g.createLinearGradient(0, 20, 0, H);
        f.addColorStop(0, color + '66'); f.addColorStop(1, color + '05');
        g.fillStyle = f; g.fill();
      } else { g.strokeStyle = color; g.lineWidth = 2.4; g.stroke(); }
    };
    const a = css('--wave1'), b = css('--wave2');
    draw(b, 9, true); draw(a, 0, true); draw(a, 0);
    if (idle || still.matches) return;
    for (const p of sparks) {
      p.x += (.0006 + speed * .004) * p.s;
      if (p.x > 1) { p.x = 0; p.y = Math.random(); }
      const i = Math.min(n - 1, Math.floor(p.x * n));
      g.globalAlpha = .25 + .6 * p.s * speed;
      g.fillStyle = p.s > .8 ? a : b;
      g.beginPath(); g.arc(p.x * w, y(i) - p.y * 34 * p.s, 1 + p.s * 1.1, 0, 7); g.fill();
    }
    g.globalAlpha = 1;
  };
  requestAnimationFrame(frame);
}

let bits = [], going = false;
export function celebrate(x, y, count = 46) {
  if (still.matches) return;
  const colors = ['--v', '--m', '--d', '--c', '--p', '--i'].map(css);
  for (let i = 0; i < count; i++) {
    const a = Math.random() * 6.283, v = 2 + Math.random() * 7;
    bits.push({x, y, vx: Math.cos(a) * v, vy: Math.sin(a) * v - 3, r: 2 + Math.random() * 4, c: colors[i % 6], a: Math.random() * 6, l: 1, round: i % 3 === 0});
  }
  if (!going) { going = true; requestAnimationFrame(step); }
}
function step() {
  const c = document.getElementById('burst'), g = c.getContext('2d');
  c.width = innerWidth; c.height = innerHeight;
  for (const b of bits) {
    b.x += b.vx; b.y += b.vy; b.vy += .19; b.vx *= .985; b.a += .16; b.l -= .014;
    g.save(); g.globalAlpha = Math.max(0, b.l); g.translate(b.x, b.y); g.rotate(b.a); g.fillStyle = b.c;
    if (b.round) { g.beginPath(); g.arc(0, 0, b.r * .7, 0, 7); g.fill(); } else g.fillRect(-b.r, -b.r / 2, b.r * 2, b.r);
    g.restore();
  }
  bits = bits.filter(b => b.l > 0);
  if (bits.length) requestAnimationFrame(step); else { going = false; g.clearRect(0, 0, c.width, c.height); }
}
