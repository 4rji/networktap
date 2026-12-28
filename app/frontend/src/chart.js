// Traffic history: one small chart per interface, with a shared time axis,
// a shared scale and one crosshair for all of them.
import { h, svg } from './dom.js';

const TICKS = [10, 100, 1000];
const HOUR = 3600e3;

// Logarithmic, so light traffic is visible on a gigabit link.
const height = (mbps) => Math.min(1, Math.log10(1 + mbps) / 3);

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
    this.charts.forEach((chart) => this.draw(chart));
  }

  clear() { this.samples = []; this.charts.clear(); this.leave(); }

  chart(name) {
    const lines = [svg('line', { class: 'base', x1: 0, x2: 1000, y1: 100, y2: 100 }),
      ...TICKS.map((t) => svg('line', { x1: 0, x2: 1000, y1: 100 - 100 * height(t), y2: 100 - 100 * height(t) }))];
    const tx = svg('path', { class: 'tx' }), rx = svg('path', { class: 'rx' });
    const cursor = h('div', { class: 'cursor', hidden: true });
    const box = h('div', { class: 'chart' },
      svg('svg', { viewBox: '0 0 1000 100', preserveAspectRatio: 'none', 'aria-hidden': 'true' }, ...lines, tx, rx), cursor);
    box.addEventListener('pointermove', (event) => this.hover(event, name, box));
    box.addEventListener('pointerleave', () => this.leave());
    const chart = { name, rx, tx, cursor };
    this.charts.set(name, chart);
    this.draw(chart);
    return [h('div', { class: 'ticks', 'aria-hidden': 'true' },
      ...TICKS.map((t) => h('span', { style: `bottom:${100 * height(t)}%` }, t))), box];
  }

  visible() {
    const end = this.samples.at(-1)?.at ?? 0;
    return { end, samples: this.samples.filter((s) => s.at >= end - this.span) };
  }

  x(at, end) { return 1000 * (1 - (end - at) / this.span); }

  draw({ name, rx, tx }) {
    const { end, samples } = this.visible();
    [rx, tx].forEach((path, i) => {
      let d = '', pen = 'M';
      for (const { at, rates } of samples) {
        if (!rates) { pen = 'M'; continue; }
        d += `${pen}${this.x(at, end).toFixed(1)} ${(100 - 100 * height(rates[name][i])).toFixed(1)}`;
        pen = 'L';
      }
      path.setAttribute('d', d);
    });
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
