// Draws the graphs. Every line is a list of values, where null means "no answer".
import { s, say, clock, day, moment } from './ui.js';

const LEFT = 48;
const RIGHT = 8;
const TOP = 22;

export function niceTop(what, lists) {
  if (what !== 'time' && what !== 'heat') return 100;
  const most = Math.max(...lists.flat().filter((v) => v !== null), what === 'heat' ? 60 : 20) * 1.1;
  const size = 10 ** Math.floor(Math.log10(most));
  return [1, 2, 3, 4, 5, 6, 8, 10].map((n) => n * size).find((n) => n >= most);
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
    const faded = (l) => data.only && l.id !== data.only;
    for (const share of plain ? [0] : [0, 0.5, 1]) {
      parts.push(s('path', { d: `M${left} ${y(most * share)}H${width - right}`, stroke: 'var(--line)' }));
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
      if (filled) parts.push(s('path', { d: fill(l.values, x, y, floor), fill: 'var(--good-fill)' }));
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
      const marks = width < 560 ? 3 : 5;
      for (let i = 0; i < marks; i++) {
        const n = Math.round((i / marks) * (count - 1));
        const t = start + (n + 1) * step;
        parts.push(s('text', { x: x(n), y: height - 6 }, count * step > 172800 ? day(t) : clock(t)));
      }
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
    svg.replaceChildren(...parts);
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
