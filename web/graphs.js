// The graphs of everything. It opens with one answer: who is the highest now. All the other
// lines are quiet, until you press a name.
import { WHAT, ask, big, h, kept, keepHere, s, say } from './ui.js';
import { draw, timeAt, secondsAt, missing } from './chart.js';
import { makerPage, linesOf, nameOf, COLORS, MOST } from './maker.js';

const KINDS = ['memory', 'cpu', 'disk', 'heat', 'time'];
const TITLES = {
  memory: 'Memory',
  cpu: 'CPU',
  disk: 'Disk',
  heat: 'Temp',
  time: innerWidth < 760 ? 'Answers' : 'Answer time',
};
const RANGES = ['hour', 'day', 'week', 'month'];
const TOP = {
  memory: 'uses the most',
  cpu: 'works the hardest',
  disk: 'is the fullest',
  heat: 'is the hottest',
  time: 'is the slowest',
};

export function graphsPage(app, id) {
  return id ? makerPage(app, id) : browsePage(app);
}

function browsePage(app) {
  const el = h('div');
  const kinds = KINDS.filter((what) => linesOf(app.state, what).length);
  if (!kinds.length) {
    el.append(
      h('h1', { class: 'head' }, 'Graphs'),
      h(
        'div',
        { class: 'card notice' },
        h('span', { class: 'soft' }, 'Add a server or a website, and its graphs show here.'),
        h('a', { class: 'button main', href: '/add' }, 'Add something'),
      ),
    );
    return { el, title: 'Graphs' };
  }
  let what = kept('graph', kinds, kinds[0]);
  let range = kept('range', RANGES, 'day');
  let chosen = ''; // the name you pressed
  let data = null;
  let at = null; // null is now
  let turn = 0;

  const tabs = h('div', { class: 'ranges', role: 'group', 'aria-label': 'What to show' });
  const spans = h('div', { class: 'ranges', role: 'group', 'aria-label': 'How far back' });
  const headline = h('p', { class: 'answer', role: 'status' });
  const when = h('span', { class: 'soft when' });
  const chart = s('svg', { class: 'chart browse-chart', tabindex: '0' });
  const list = h('div', { class: 'names' });
  const more = h('p', { class: 'small soft' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const own = h('div');

  const choose = () => {
    const button = (name, on, press) =>
      h('button', { type: 'button', 'aria-pressed': String(on), 'data-key': 'g-' + name, onclick: press }, name);
    tabs.hidden = kinds.length < 2;
    tabs.replaceChildren(
      ...kinds.map((k) =>
        button(TITLES[k], k === what, () => {
          what = k;
          chosen = '';
          keepHere('graph', k);
          choose();
          load();
        }),
      ),
    );
    spans.replaceChildren(
      ...RANGES.map((r) =>
        button(big(r), r === range, () => {
          range = r;
          keepHere('range', r);
          choose();
          load();
        }),
      ),
    );
  };

  // Eight lines are the most anyone can read, so only the highest ones.
  const highest = () =>
    linesOf(app.state, what)
      .toSorted((a, b) => (b.now ?? -1) - (a.now ?? -1))
      .slice(0, MOST);

  async function load() {
    const mine = ++turn;
    const things = highest();
    try {
      const next = await ask('GET', `history?what=${what}&range=${range}&things=${things.map((t) => t.id).join(',')}`);
      if (mine !== turn) return;
      data = { ...next, what, range, things: things.filter((t) => next.lines[t.id]) };
      at = null;
      wrong.textContent = '';
    } catch (e) {
      if (mine === turn) wrong.textContent = e.message;
      return;
    }
    paint();
  }

  function paint() {
    if (!data?.things.length) return;
    const { things, lines, end, step } = data;
    const count = lines[things[0].id].length;
    const first = things[0].id;
    const focus = things.some((t) => t.id === chosen) ? chosen : first;
    const words = (t) => {
      if (at === null) return t.now == null ? 'off' : say(data.what, t.now);
      const v = lines[t.id][at];
      const added = app.state.things.find((x) => x.id === t.id.split(':')[0])?.added ?? 0;
      return v === null
        ? missing(secondsAt(at, count, end, step), added, data.downs[t.id], data.gaps, step)
        : say(data.what, v);
    };
    const it = things.find((t) => t.id === focus);
    const top = focus === first && at === null && things.length > 1 && it.now != null;
    headline.replaceChildren(
      h('b', {}, it.name),
      ' ' + (top ? TOP[data.what] + ', ' : ''),
      h('b', { class: 'number' }, words(it)),
    );
    when.textContent = at === null ? 'Now' : timeAt(at, count, end, step);
    const quietFirst = things.toSorted((a, b) => (a.id === focus) - (b.id === focus));
    draw(chart, {
      lines: quietFirst.map((t) => ({
        id: t.id,
        values: lines[t.id],
        quiet: t.id !== focus,
        color: t.id === focus ? 'var(--c1)' : 'var(--bar)',
      })),
      what: data.what,
      end,
      step,
      height: innerWidth < 760 ? 210 : 330,
      at,
      downs: data.downs[focus].map((d) => ({ ...d, name: it.name })),
      label: `${big(WHAT[data.what])} for the last ${data.range}. ${headline.textContent}`,
    });
    list.replaceChildren(
      h(
        'div',
        { class: 'name-row soft small' },
        h('span', {}, ''),
        h('span', {}, 'Highest'),
        h('span', {}, at === null ? 'Now' : 'Then'),
      ),
      ...things.map((t) => {
        const seen = lines[t.id].filter((v) => v !== null);
        return h(
          'button',
          {
            class: 'name-row',
            type: 'button',
            'aria-pressed': String(t.id === focus),
            'data-key': 'n-' + t.id,
            onclick: () => {
              chosen = t.id;
              paint();
            },
          },
          h('span', {}, t.name),
          h('span', { class: 'soft' }, seen.length ? say(data.what, Math.max(...seen)) : '–'),
          h('b', {}, words(t)),
        );
      }),
    );
    const all = linesOf(app.state, data.what).length;
    more.textContent = all > MOST ? `These ${MOST} are the highest of ${all}. Every one has its own page too.` : '';
  }

  function showOwn() {
    const graphs = app.state.settings.graphs;
    own.replaceChildren(
      ...(graphs.length
        ? [
            h('h2', { class: 'section' }, 'Your graphs'),
            h(
              'div',
              { class: 'kept' },
              graphs.map((g) => small(app, g)),
            ),
          ]
        : []),
    );
  }

  const point = (e) => {
    if (!chart.at) return;
    at = chart.at(e.clientX - chart.getBoundingClientRect().left);
    paint();
  };
  const back = () => {
    at = null;
    paint();
  };
  chart.addEventListener('pointermove', point);
  chart.addEventListener('pointerdown', point);
  chart.addEventListener('pointerleave', back);
  chart.addEventListener('blur', back);
  chart.addEventListener('keydown', (e) => {
    const go = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!go || !data) return;
    e.preventDefault();
    const last = data.lines[data.things[0].id].length - 1;
    at = Math.max(0, Math.min(last, (at ?? last) + go));
    paint();
  });

  el.append(
    h(
      'div',
      { class: 'graphs-head' },
      h('h1', { class: 'head' }, 'Graphs'),
      h('a', { class: 'button', href: '/graphs/new' }, 'Make your own'),
    ),
    h('div', { class: 'graphs-bar' }, tabs, spans),
    h(
      'div',
      { class: 'card browse' },
      h('div', { class: 'browse-graph' }, h('div', { class: 'answer-line' }, headline, when), chart, wrong),
      h('div', {}, list, more),
    ),
    own,
  );
  choose();
  requestAnimationFrame(() => {
    load();
    showOwn();
  });
  let checked = app.state.checked;
  const fresh = () => {
    if (app.state.checked === checked || at !== null) return;
    checked = app.state.checked;
    load();
  };
  return { el, title: 'Graphs', fresh };
}

// One of your graphs, small. Press it to open it.
function small(app, g) {
  const chart = s('svg', { class: 'chart gap', height: 70 });
  ask('GET', `history?what=${g.what}&range=${g.range}&things=${g.things.join(',')}`)
    .then((d) => {
      const lines = g.things.filter((id) => d.lines[id]).map((id, i) => ({ values: d.lines[id], color: COLORS[i] }));
      if (lines.length)
        draw(chart, { lines, what: g.what, end: d.end, step: d.step, height: 70, plain: true, label: '' });
    })
    .catch(() => {});
  return h(
    'a',
    { class: 'card', href: '/graphs/' + g.id },
    h('div', { class: 'strong' }, `${big(WHAT[g.what])}, last ${g.range}`),
    h('div', { class: 'small soft' }, g.things.map((id) => nameOf(app.state, id, g.what)).join(', ')),
    chart,
    g.warn && h('div', { class: 'small soft gap' }, `Sends a message ${g.side} ${say(g.what, g.limit)}`),
  );
}
