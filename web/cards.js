// The graphs on the page of one server or website.
import { WHAT, big, h, heat, knowsGraphs, lighter, lookNow, s, say, span, usedOf } from './ui.js';
import { draw, fromWhen, missing, secondsAt, timeAt } from './chart.js';
import { paintOf } from './colors.js';

// One graph with its name, the number now, and a line that follows your finger.
export function graphCard({ what, name = big(WHAT[what]), now, calm, values, t, data, range, height, pin }) {
  const chart = s('svg', { class: 'chart', height }); // the height is known before the lines are
  const calmly = () =>
    [calm && h('span', {}, calm), h('small', { class: 'soft' }, fromWhen(data, values.length, range))].filter(Boolean);
  const note = h('p', {}, calmly());
  const view = {
    lines: [{ values, color: paintOf(lookNow().color), fill: lookNow().style }],
    what,
    end: data.end,
    step: data.step,
    height,
    filled: true,
    downs: data.outages,
    gaps: data.gaps,
    label: `${name} for the last ${range}, now ${now}`,
  };
  const point = (e) => {
    // Other words may need less space. The page must not move because of that.
    note.style.minHeight ||= note.offsetHeight + 'px';
    const i = chart.at(e.clientX - chart.getBoundingClientRect().left);
    note.textContent =
      timeAt(i, values.length, data.end, data.step) +
      ': ' +
      (values[i] === null
        ? missing(secondsAt(i, values.length, data.end, data.step), t.added, data.outages, data.gaps, data.step)
        : say(what, values[i]));
    chart.classList.add('pointing');
    draw(chart, { ...view, at: i });
  };
  chart.addEventListener('pointermove', point);
  chart.addEventListener('pointerdown', point);
  chart.addEventListener('pointerleave', () => {
    knowsGraphs();
    chart.classList.remove('pointing');
    note.replaceChildren(...calmly());
    draw(chart, view);
  });
  requestAnimationFrame(() => draw(chart, view));
  return h(
    'div',
    { class: 'graph' },
    h('div', { class: 'graph-top' }, h('span', {}, name), h('b', {}, now)),
    chart,
    h('div', { class: 'graph-foot' }, note, pin.button),
    pin.full,
  );
}

// The heat of the CPU and of every drive in one graph. Point at a name, and the others fade.
export function heatCard(lines, t, data, range, height, pin, rest) {
  const chart = s('svg', { class: 'chart', height }); // the height is known before the lines are
  const count = lines[0].values.length;
  let at = null;
  let only = null;
  lines.forEach((l, i) => {
    l.color = `var(--c${i + 1})`;
    l.shown = h('b', {}, heat(l.now));
  });
  const when = h('b', {});
  const from = h('p', {}, h('small', { class: 'soft' }, fromWhen(data, count, range)));
  const why = h('small');
  const paint = () => {
    when.textContent = at === null ? '' : timeAt(at, count, data.end, data.step);
    for (const l of lines) {
      const v = at === null ? l.now : l.values[at];
      l.shows = v ?? undefined; // the number beside its name
      l.shown.textContent = heat(v);
    }
    // Why there is no number is said once, not beside every name.
    const none = at !== null && lines.every((l) => l.values[at] === null);
    why.textContent = none
      ? missing(secondsAt(at, count, data.end, data.step), t.added, data.outages, data.gaps, data.step) + ', '
      : '';
    draw(chart, {
      lines,
      what: 'heat',
      end: data.end,
      step: data.step,
      height,
      filled: true,
      names: true,
      downs: data.outages,
      gaps: data.gaps,
      only,
      at,
      label: `Temperature for the last ${range}. ${lines.map((l) => `${l.name} ${heat(l.now)}`).join(', ')}`,
    });
  };
  const point = (e) => {
    at = chart.at(e.clientX - chart.getBoundingClientRect().left);
    chart.classList.add('pointing');
    paint();
  };
  chart.addEventListener('pointermove', point);
  chart.addEventListener('pointerdown', point);
  chart.addEventListener('pointerleave', () => {
    at = null;
    chart.classList.remove('pointing');
    paint();
  });
  const { props } = lighter((id) => {
    only = id;
    paint();
  });
  requestAnimationFrame(paint);
  return h(
    'div',
    { class: 'graph' },
    h('div', { class: 'graph-top' }, h('span', {}, 'Temperature'), h('span', {}, why, when)),
    chart,
    h(
      'div',
      { class: 'legend' },
      lines.map((l) =>
        h(
          'button',
          { type: 'button', style: '--mine: ' + l.color, ...props(l.id) },
          h('i'),
          h('span', {}, l.name),
          l.shown,
        ),
      ),
    ),
    rest > 0 &&
      h(
        'p',
        { class: 'small soft' },
        `These are the ${lines.length} hottest. The other ${rest === 1 ? 'one is' : rest + ' are'} in the list of drives.`,
      ),
    h('div', { class: 'graph-foot' }, from, pin.button),
    pin.full,
  );
}

export function noteFor(what, values, t, data) {
  if (what === 'memory' && t.memTotal) return usedOf(t.memUsed, t.memTotal);
  if (what === 'disk' && t.diskTotal)
    return (
      usedOf(t.diskUsed, t.diskTotal) +
      (t.fullIn || data.thing.fullIn ? `. At this speed it is full in about ${span(data.thing.fullIn * 86400)}` : '')
    );
  return usual(what, values) + peak(what, values, data);
}

// The usual value is the one in the middle, so one bad minute does not change it.
function usual(what, values) {
  const all = values.filter((v) => v !== null).sort((a, b) => a - b);
  return what === 'time' && all.length > 4 ? `Usually ${say(what, all[Math.floor(all.length / 2)])}. ` : '';
}

export function peak(what, values, data) {
  let most = -1,
    at = 0;
  values.forEach((v, i) => {
    if (v !== null && v > most) {
      most = v;
      at = i;
    }
  });
  return (
    { cpu: 'Busiest', heat: 'Hottest', time: 'Slowest', memory: 'Highest', disk: 'Highest' }[what] +
    ` at ${timeAt(at, values.length, data.end, data.step)}, ${say(what, most)}`
  );
}
