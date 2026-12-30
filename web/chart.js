// Draws the graphs. Every line is a list of values, where null means "no answer".
import { s, say, span, clock, knowsGraphs, day, moment, hourName, toHeat, fromHeat } from './ui.js';

const LEFT = 48;
const RIGHT = 8;
const TOP = 22;
const FILLS = { soft: 0.16, solid: 0.85 }; // how strong the color under a line is

// The lowest and highest number at the side. Everything starts at 0, except temperature:
// 0 degrees means nothing, and all the lines would lie on top of each other.
export function sides(what, lists, limit = 0, fit = false) {
  const all = lists.flat().filter((v) => v !== null);
  if (what !== 'time' && what !== 'heat') {
    // Low lines get a lower top, so they do not all lie at the bottom.
    const high = Math.max(0, limit, ...all) * 1.04;
    // A CPU that does nothing all day would be a flat line, but 2% must not look like a mountain.
    const tops = what === 'cpu' ? [10, 20, 40, 60] : [20, 40, 60];
    return [0, (fit && tops.find((n) => n >= high)) || 100];
  }
  if (what === 'heat') {
    const shown = [...all, ...(limit > 0 ? [limit] : [])].map(toHeat);
    if (!shown.length) shown.push(toHeat(40));
    const low = Math.min(...shown) - 1;
    const high = Math.max(...shown) + 1;
    // At least 20 degrees, so one degree more does not look like a fire. The lines are in the middle.
    for (const size of [5, 10, 15, 20, 25, 50, 100]) {
      const from = Math.round((low + high) / 2 / size - 2) * size;
      if (from <= low && from + 4 * size >= high) return [fromHeat(from), fromHeat(from + 4 * size)];
    }
  }
  const most = Math.max(...all, 20) * 1.1;
  const size = 10 ** Math.floor(Math.log10(most));
  // These can all be cut in four without a broken number.
  return [0, [1.2, 1.6, 2, 2.4, 2.8, 3.2, 4, 6, 8, 10].map((n) => Math.round(n * size)).find((n) => n >= most)];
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
    for (let t = first.getTime() / 1000; t < end; t += every) {
      const at = new Date(t * 1000);
      const midnight = !at.getHours() && !at.getMinutes();
      if (t >= start) out.push([t, midnight ? day(t) : every < 3600 ? clock(t) : hourName(at.getHours())]);
    }
    return out;
  }
  const days = [1, 2, 5, 7, 14].find((d) => fits(d * 86400, room < 420 ? 56 : 80)) || 30;
  const last = new Date(end * 1000);
  last.setHours(0, 0, 0, 0);
  const lastDay = () => last.getTime() / 1000;
  for (; lastDay() >= start; last.setDate(last.getDate() - days)) out.unshift([lastDay(), day(lastDay())]);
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

// How much space the names need. On a phone only the number fits, the names are under the graph.
const nameOf = (l) => (l.name.length > 19 ? l.name.slice(0, 11).trim() + '…' + l.name.slice(-6).trim() : l.name);
const room = (lines, width) => (width < 520 ? 40 : 62 + Math.max(...lines.map((l) => nameOf(l).length)) * 7.4);

// endNames writes each name at the end of its line. Close ones move apart.
function endNames(lines, what, y, x, top, floor, faded, width, onlyNames) {
  const list = lines
    .map((l) => ({ l, v: l.values.findLast((v) => v !== null) }))
    .filter((n) => n.v !== undefined)
    .sort((a, b) => b.v - a.v);
  const GAP = 18;
  let last = -Infinity;
  for (const n of list) last = n.y = Math.max(y(n.v), last + GAP);
  last = floor + GAP;
  for (const n of list.toReversed()) last = n.y = Math.min(n.y, last - GAP);
  return list.map(({ l, v, y: at }) => {
    const text = s('text', {
      x,
      y: Math.max(top, at) + 5,
      opacity: faded(l) ? 0.2 : 1,
      style: `fill: ${l.color}; font-weight: 600; font-size: 14px`,
    });
    const number = say(what, l.shows ?? v).replace(/ .*/, '°');
    text.textContent = onlyNames ? nameOf(l) : number + (width < 520 ? '' : ' ' + nameOf(l));
    return text;
  });
}

// readings writes the number beside each dot. More than three lie on each other, and the list
// under the graph has them already.
function readings(list, what, x, y, { left, right, top, floor }) {
  if (list.length > 3) return [];
  const all = list.toSorted((a, b) => b.v - a.v).map(({ l, v }) => ({ l, words: say(what, v), y: y(v) }));
  const GAP = 17;
  let last = top - GAP + 8;
  for (const n of all) last = n.y = Math.max(n.y, last + GAP);
  last = floor - 8 + GAP;
  for (const n of all.toReversed()) last = n.y = Math.min(n.y, last - GAP);
  // All on the same side, and never outside of the graph.
  const wide = Math.max(0, ...all.map((n) => n.words.length)) * 8.4;
  const before = x + 11 + wide > right - 4 && x - 11 - wide >= left;
  return all.map((n) =>
    s(
      'text',
      {
        x: before ? x - 11 : x + 11,
        y: n.y + 5,
        'text-anchor': before ? 'end' : 'start',
        class: 'reading',
        style: `fill: ${n.l.color}`,
      },
      n.words,
    ),
  );
}

// draw fills one svg. It draws again when the page gets wider or narrower.
export function draw(svg, data) {
  const paint = () => {
    const width = svg.clientWidth;
    if (!width) return;
    const { lines, what, end, step, height = 280, plain, filled, downs = [], gaps = [], limit, at, label } = data;
    const names = data.names && !(data.names === 'only' && width < 520);
    const count = lines[0]?.values.length || 1;
    const left = plain ? 0 : LEFT,
      right = plain ? 0 : names ? room(lines, width) : RIGHT,
      top = plain ? 4 : filled ? 8 : TOP,
      floor = height - (plain ? 1 : 26);
    const [least, most] =
      data.sides ||
      sides(
        what,
        lines.map((l) => l.values),
        limit,
        data.fit,
      );
    const x = (i) => left + (count > 1 ? i / (count - 1) : 0) * (width - left - right);
    const y = (v) => floor - ((Math.min(Math.max(v, least), most) - least) / (most - least)) * (floor - top);
    const start = end - count * step;
    const where = (t) => Math.min(width - right, Math.max(left, x((t - start) / step - 0.5)));
    svg.setAttribute('viewBox', `0 0 ${width} ${height}`);
    svg.setAttribute('height', height);
    svg.setAttribute('role', 'img');
    // Without words it is only a picture, and the number stands beside it.
    if (label) svg.setAttribute('aria-label', label);
    else svg.setAttribute('aria-hidden', 'true');
    const parts = [];
    const ticks = [];
    const fills = []; // under the light lines
    const faded = (l) => data.only && l.id !== data.only;
    const few = height < 180 || most - least === 10; // 2.5% would be a broken number
    for (const share of plain ? [0] : few ? [0, 0.5, 1] : [0, 0.25, 0.5, 0.75, 1]) {
      const v = least + (most - least) * share;
      parts.push(s('path', { d: `M${left} ${y(v)}H${width - right}`, stroke: 'var(--grid)' }));
      if (!plain) parts.push(s('text', { x: 0, y: y(v) + 4 }, say(what, v).replace('under 1 ms', '0 ms')));
    }
    // Nobody checked in this time. What Proxmox remembers of it is still a line.
    for (const g of gaps) {
      const from = where(g.start),
        to = where(g.end);
      const middle = (g.start + g.end) / 2;
      const block = Math.round((middle - start) / step - 0.5);
      if (!g.word || to - from < 3 || lines.some((l) => (l.values[block] ?? null) !== null)) continue;
      parts.push(
        s('rect', {
          x: from,
          y: top,
          width: to - from,
          height: floor - top,
          fill: 'var(--gap)',
          opacity: plain ? 0.4 : 0.75,
        }),
      );
      if (plain || to - from < g.word.length * 7.4 + 8) continue;
      const words = { x: (from + to) / 2, y: (top + floor) / 2 + 4, 'text-anchor': 'middle' };
      parts.push(s('text', words, g.word));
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
      if (FILLS[l.fill] && what !== 'heat')
        fills.push(
          s('path', {
            d: fill(l.values, x, y, floor),
            fill: l.color,
            'fill-opacity': FILLS[l.fill],
            opacity: faded(l) ? 0.2 : 1,
          }),
        );
      parts.push(
        s('path', {
          d: path(l.values, x, y),
          fill: 'none',
          stroke: l.color,
          'stroke-width': l.width ?? (plain || filled ? 2 : 2.5),
          'stroke-linejoin': 'round',
          'stroke-linecap': 'round',
          opacity: faded(l) ? 0.15 : 1,
        }),
      );
    }
    if (limit > 0 && limit >= least && limit <= most)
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
        if (at + half < width - (names ? right + 20 : 44))
          parts.push(s('text', { x: at, y: height - 6, 'text-anchor': 'middle' }, words));
      }
      parts.push(
        s('text', { x: names ? width - right : width, y: height - 6, 'text-anchor': names ? 'middle' : 'end' }, 'Now'),
      );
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
    if (!plain) {
      const seen = here.filter((l) => !faded(l)).map((l) => ({ l, v: l.values[at] }));
      parts.push(...readings(seen, what, x(at), y, { left, right: width - right, top, floor }));
    }
    if (names)
      parts.push(...endNames(lines, what, y, width - right + 10, top, floor, faded, width, data.names === 'only'));
    svg.replaceChildren(...fills, ...ticks, ...parts);
    // The line must not go through its own number.
    for (const text of svg.querySelectorAll('.reading')) {
      const { x, y, width, height } = text.getBBox();
      text.before(s('rect', { x: x - 4, y, width: width + 8, height, rx: 5, fill: 'var(--card)' }));
    }
    svg.at = (px) => Math.max(0, Math.min(count - 1, Math.round(((px - left) / (width - left - right)) * (count - 1))));
    svg.time = (i) => end - (count - 1 - i) * step;
  };
  svg.paint = paint;
  if (!svg.watching) {
    svg.watching = new ResizeObserver(() => svg.paint());
    svg.watching.observe(svg);
  }
  paint();
}

// What to say about a moment without a value.
export function missing(t, watched, downs, gaps = [], step = 0) {
  if (t < watched) return 'not watched yet';
  const gap = gaps.find((g) => g.start <= t && t - step <= g.end);
  if (gap) return gap.word?.toLowerCase() || 'Porchlight was off';
  return downs.some((d) => d.start <= t && t <= (d.end ?? Infinity)) ? 'down' : 'no answer';
}

export const secondsAt = (i, count, end, step) => Math.min(end - (count - 1 - i) * step, Date.now() / 1000);
export const timeAt = (i, count, end, step) => {
  const t = secondsAt(i, count, end, step); // the newest block is not over yet
  return count * step > 172800 || day(t) !== day(Date.now() / 1000) ? moment(t) : clock(t);
};

const SECONDS = { hour: 3600, day: 86400, week: 7 * 86400, month: 30 * 86400 };
// From when to when a graph goes. With less history than somebody asked for, it says that too.
export function fromWhen({ end, step }, count, range) {
  const long = count * step;
  const from = `${timeAt(0, count, end, step)} to now.`;
  return long < SECONDS[range] * 0.95 ? `${from} That is all there is so far, ${span(long)}.` : from;
}

const STAYS = 10_000;

// Calls show with the moment under the mouse or finger, and with null when it is over. A mouse
// ends it when it leaves. After a finger it stays for a while, or until a tap somewhere else.
// It remembers the time, because the place in the list is another time when new numbers come.
export function follow(chart, show) {
  let when = null;
  let timer = 0;
  const end = () => {
    if (when === null) return;
    clearTimeout(timer);
    removeEventListener('pointerdown', outside, true);
    when = null;
    chart.classList.remove('pointing');
    knowsGraphs();
    show(null);
  };
  const outside = (e) => chart.contains(e.target) || end();
  const wait = (e) => {
    clearTimeout(timer);
    if (e.pointerType !== 'mouse') timer = setTimeout(end, STAYS);
  };
  const point = (e) => {
    if (!chart.at) return;
    const i = chart.at(e.clientX - chart.getBoundingClientRect().left);
    if (when === null) addEventListener('pointerdown', outside, true);
    when = chart.time(i);
    chart.classList.add('pointing');
    show(i);
    wait(e);
  };
  chart.addEventListener('pointermove', point);
  chart.addEventListener('pointerdown', point);
  chart.addEventListener('pointercancel', end); // the finger scrolls the page
  chart.addEventListener('pointerleave', (e) => (e.pointerType === 'mouse' ? end() : when !== null && wait(e)));
  // Where that moment is in new numbers.
  const at = (count, last, step) => {
    if (when === null) return null;
    const i = count - 1 - Math.round((last - when) / step);
    if (i >= 0 && i < count) return i;
    end();
    return null;
  };
  return { at };
}
