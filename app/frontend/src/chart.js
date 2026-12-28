// Traffic history: one small chart per interface, with a shared time axis,
// a shared scale and one crosshair for all of them.
import { h, svg } from './dom.js';

const TICKS = [0, 0.5, 1]; // Fractions of the scale
const HOUR = 3600e3;

// The top of the scale: the first of 1, 2, 5, 10, 20, 50… that fits the peak.
// It never goes below 1 Mbps, so background noise does not look like traffic.
function ceiling(peak) {
  for (let power = 1; ; power *= 10) {
    for (const step of [1, 2, 5]) if (!(peak > step * power)) return step * power;
  }
}

export class History {
  constructor(tooltip) {
    this.samples = []; // {at, rates: {enp1s0: [rx, tx], …}}, rates is null when unknown
    this.charts = new Map();
    this.tooltip = tooltip;
    this.span = 300e3;
  }

  setInterval(seconds) { this.span = Math.max(300, seconds * 60) * 1000; }

  add(state) {
    const rates = state.measured && Object.fromEntries(state.interfaces.map((i) => [i.name, [i.rx, i.tx]]));
    const now = Date.now();
    this.samples.push({ at: now, rates: rates || null });
    while (this.samples[0].at < now - HOUR) this.samples.shift();
    this.draw();
  }

  clear() { this.samples = []; this.charts.clear(); this.leave(); }

  chart(name) {
    const lines = TICKS.map((t) => svg('line', { class: t ? '' : 'base', x1: 0, x2: 1000, y1: 100 - 100 * t, y2: 100 - 100 * t }));
    const labels = TICKS.map((t) => h('span', { style: `bottom:${100 * t}%` }));
    const tx = svg('path', { class: 'tx' }), rx = svg('path', { class: 'rx' });
    const cursor = h('div', { class: 'cursor', hidden: true });
    const box = h('div', { class: 'chart' },
      svg('svg', { viewBox: '0 0 1000 100', preserveAspectRatio: 'none', 'aria-hidden': 'true' }, ...lines, tx, rx), cursor);
    box.addEventListener('pointermove', (event) => this.hover(event, name, box));
    box.addEventListener('pointerleave', () => this.leave());
    this.charts.set(name, { name, rx, tx, cursor, labels });
    this.draw();
    return [h('div', { class: 'ticks', 'aria-hidden': 'true' }, ...labels), box];
  }

  visible() {
    const end = this.samples.at(-1)?.at ?? 0;
    return { end, samples: this.samples.filter((s) => s.at >= end - this.span) };
  }

  x(at, end) { return 1000 * (1 - (end - at) / this.span); }

  draw() {
    const { end, samples } = this.visible();
    let peak = 0;
    for (const { rates } of samples) {
      for (const pair of Object.values(rates ?? {})) peak = Math.max(peak, ...pair);
    }
    const top = ceiling(peak);
    for (const { name, rx, tx, labels } of this.charts.values()) {
      TICKS.forEach((t, i) => { labels[i].textContent = t * top; });
      [rx, tx].forEach((path, i) => {
        let d = '', pen = 'M';
        for (const { at, rates } of samples) {
          if (!rates) { pen = 'M'; continue; }
          d += `${pen}${this.x(at, end).toFixed(1)} ${(100 - 100 * rates[name][i] / top).toFixed(1)}`;
          pen = 'L';
        }
        path.setAttribute('d', d);
      });
    }
  }

  hover(event, name, box) {
    const { end, samples } = this.visible();
    const area = box.getBoundingClientRect();
    const at = end - this.span * (1 - (event.clientX - area.left) / area.width);
    const known = samples.filter((s) => s.rates);
    if (!known.length) return this.leave();
    const near = known.reduce((a, b) => (Math.abs(b.at - at) < Math.abs(a.at - at) ? b : a));
    for (const { cursor } of this.charts.values()) {
      cursor.hidden = false;
      cursor.style.left = `${this.x(near.at, end) / 10}%`;
    }
    const [rx, tx] = near.rates[name];
    this.tooltip.replaceChildren(
      h('small', {}, `${name} · ${new Date(near.at).toLocaleTimeString()}`),
      h('div', {}, h('i', { class: 'key rx' }), h('b', {}, rx.toFixed(1)), h('small', {}, 'Mbps RX')),
      h('div', {}, h('i', { class: 'key tx' }), h('b', {}, tx.toFixed(1)), h('small', {}, 'Mbps TX')));
    this.tooltip.hidden = false;
    const { width, height: tall } = this.tooltip.getBoundingClientRect();
    this.tooltip.style.left = `${event.clientX + 14 + width > innerWidth ? event.clientX - 14 - width : event.clientX + 14}px`;
    this.tooltip.style.top = `${Math.min(event.clientY + 14, innerHeight - tall - 8)}px`;
  }

  leave() {
    this.tooltip.hidden = true;
    for (const { cursor } of this.charts.values()) cursor.hidden = true;
  }
}
