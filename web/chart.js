// Draws the graphs. Every line is a list of values, where null means "no answer".
import { s, say, clock, day, moment, hourName } from './ui.js';

const LEFT = 48;
const RIGHT = 8;
const TOP = 22;

export function niceTop(what, lists) {
  if (what !== 'time' && what !== 'heat') return 100;
  const most = Math.max(...lists.flat().filter((v) => v !== null), what === 'heat' ? 60 : 20) * 1.1;
  const size = 10 ** Math.floor(Math.log10(most));
  // These can all be cut in four without a broken number.
  return [1.2, 1.6, 2, 2.4, 2.8, 3.2, 4, 6, 8, 10].map((n) => Math.round(n * size)).find((n) => n >= most);
}

// Round times for the bottom: every 10 minutes, every 3 hours, every day.
const MINUTES = [1, 2, 5, 10, 15, 20, 30, 60, 120, 180, 240, 360, 720];
function times(start, end, room) {
  const seconds = end - start;
  const fits = (every, least) => (every / seconds) * room >= least;
  const every = MINUTES.map((m) => m * 60).find((e) => fits(e, room < 420 ? (e < 3600 ? 72 : 56) : 80));
  const first = new Date(start * 1000);
  first.setHours(0, 0, 0, 0);
  const out = [];
  if (every && seconds < 172800) {
    for (let t = first / 1000; t < end; t += every) {
      if (t >= start) out.push([t, every < 3600 ? clock(t) : hourName(new Date(t * 1000).getHours())]);
    }
    return out;
  }
  const days = [1, 2, 5, 7, 14].find((d) => fits(d * 86400, room < 420 ? 56 : 80)) || 30;
  const last = new Date(end * 1000);
  last.setHours(0, 0, 0, 0);
  for (; last / 1000 >= start; last.setDate(last.getDate() - days)) out.unshift([last / 1000, day(last / 1000)]);
  return out;
}

function path(values, x, y) {
  let pen = false;
  let out = '';
  values.forEach((v, i) => {
    if (v === null) {
      pen = false;
      return;
    }
    // A value alone between two gaps still gets a dot.
    if (!pen && (values[i + 1] ?? null) === null) out += `M${x(i).toFixed(1)} ${y(v).toFixed(1)}h.01`;
    else out += (pen ? 'L' : 'M') + x(i).toFixed(1) + ' ' + y(v).toFixed(1);
    pen = true;
  });
  return out;
}

function fill(values, x, y, floor) {
  let out = '';
  for (let i = 0; i < values.length; i++) {
    if (values[i] === null) continue;
    let j = i;
    while (j + 1 < values.length && values[j + 1] !== null) j++;
    out +=
      path(values.slice(i, j + 1), (k) => x(k + i), y) + `L${x(j).toFixed(1)} ${floor}L${x(i).toFixed(1)} ${floor}Z`;
    i = j;
  }
  return out;
}

// draw fills one svg. It draws again when the page gets wider or narrower.
export function draw(svg, data) {
  const paint = () => {
    const width = svg.clientWidth;
    if (!width) return;
    const { lines, what, end, step, height = 280, plain, mini, filled, downs = [], limit, at, label } = data;
    const count = lines[0]?.values.length || 1;
    const left = plain ? 0 : LEFT,
      right = plain ? 0 : RIGHT,
      top = plain ? 4 : filled ? 8 : TOP,
      floor = height - (plain ? 1 : 26);
    const most =
      data.top ||
      niceTop(
        what,
        lines.map((l) => l.values),
      );
    const x = (i) => left + (count > 1 ? i / (count - 1) : 0) * (width - left - right);
    const y = (v) => floor - (Math.min(v, most) / most) * (floor - top);
    const start = end - count * step;
    const where = (t) => Math.min(width - right, Math.max(left, x((t - start) / step - 0.5)));
    svg.setAttribute('viewBox', `0 0 ${width} ${height}`);
    svg.setAttribute('height', height);
    svg.setAttribute('role', 'img');
    svg.setAttribute('aria-label', label || '');
    const parts = [];
    const ticks = [];
    const fills = []; // under the light lines
    const faded = (l) => data.only && l.id !== data.only;
    for (const share of plain ? [0] : [0, 0.25, 0.5, 0.75, 1]) {
      parts.push(s('path', { d: `M${left} ${y(most * share)}H${width - right}`, stroke: 'var(--grid)' }));
      if (!plain)
        parts.push(s('text', { x: 0, y: y(most * share) + 4 }, say(what, most * share).replace('under 1 ms', '0 ms')));
    }
    let taken = Infinity;
    // From new to old, so the newest name wins when two are too close.
    for (const d of [...downs].sort((a, b) => b.start - a.start)) {
      const from = where(d.start),
        to = Math.max(where(d.end ?? end), from + 2);
      parts.push(s('rect', { x: from, y: top, width: to - from, height: floor - top, fill: 'var(--down)' }));
      const late = from > width - 170;
      const wide = (d.name?.length + 9) * 7.2;
      const at0 = late ? to - wide : from;
      if (d.name && !plain && !filled && at0 + wide < taken) {
        taken = at0 - 6;
        parts.push(
          s(
            'text',
            {
              x: late ? to : from,
              y: 14,
              'text-anchor': late ? 'end' : 'start',
              style: 'fill: var(--bad); font-weight: 600',
            },
            d.name + ' was down',
          ),
        );
      }
    }
    for (const l of lines) {
      if (filled && lines.length === 1)
        fills.push(s('path', { d: fill(l.values, x, y, floor), fill: 'var(--good-fill)' }));
      parts.push(
        s('path', {
          d: path(l.values, x, y),
          fill: 'none',
          stroke: l.color,
          'stroke-width': plain || filled ? 2 : 2.5,
          'stroke-linejoin': 'round',
          'stroke-linecap': 'round',
          opacity: faded(l) ? 0.15 : 1,
        }),
      );
    }
    if (limit > 0 && limit <= most)
      parts.push(
        s('path', {
          d: `M${left} ${y(limit)}H${width - right}`,
          stroke: 'var(--bad)',
          'stroke-width': 1.5,
          'stroke-dasharray': '6 5',
        }),
      );
    if (!plain) {
      const until = Math.min(end, Date.now() / 1000);
      const place = (t) => left + ((t - start - step) / (until - start - step)) * (width - left - right);
      for (const [t, words] of times(start, until, width - left - right)) {
        const at = place(t);
        if (at < left || at > width - right) continue;
        ticks.push(s('path', { d: `M${at.toFixed(1)} ${top}V${floor}`, stroke: 'var(--grid)' }));
        const half = words.length * 3.6;
        if (at + half < width - 44) parts.push(s('text', { x: at, y: height - 6, 'text-anchor': 'middle' }, words));
      }
      parts.push(s('text', { x: width, y: height - 6, 'text-anchor': 'end' }, 'Now'));
    }
    // The moment you look at is a dot on each line. No data, no dot.
    const here = at === undefined || at === null ? [] : lines.filter((l) => (l.values[at] ?? null) !== null);
    if (here.length && !plain) {
      parts.push(s('path', { d: `M${x(at)} ${top}V${floor}`, stroke: 'var(--edge)', 'stroke-dasharray': '2 5' }));
    }
    for (const l of here) {
      const dot = { cx: x(at), cy: y(l.values[at]), r: 5, fill: l.color, stroke: 'var(--card)', 'stroke-width': 2 };
      parts.push(s('circle', { ...dot, opacity: faded(l) ? 0.15 : 1 }));
    }
    svg.replaceChildren(...fills, ...ticks, ...parts);
    svg.at = (px) => Math.max(0, Math.min(count - 1, Math.round(((px - left) / (width - left - right)) * (count - 1))));
    svg.edges = { left, right };
  };
  svg.paint = paint;
  if (!svg.watching) {
    svg.watching = new ResizeObserver(() => svg.paint());
    svg.watching.observe(svg);
  }
  paint();
}

// What to say about a moment without a value.
export function missing(t, watched, downs) {
  if (t < watched) return 'not watched yet';
  return downs.some((d) => d.start <= t && t <= (d.end ?? Infinity)) ? 'down' : 'no answer';
}

export const secondsAt = (i, count, end, step) => Math.min(end - (count - 1 - i) * step, Date.now() / 1000);
export const timeAt = (i, count, end, step) => {
  const t = secondsAt(i, count, end, step); // the newest block is not over yet
  return count * step > 172800 ? moment(t) : clock(t);
};
