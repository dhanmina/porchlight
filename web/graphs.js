// The graphs of everything. Each server or website has its own row, and what changed comes first.
import {
  focusKey,
  clock,
  day,
  STATUS,
  WHAT,
  big,
  graphHint,
  h,
  icon,
  isPhone,
  kept,
  keepHere,
  lookNow,
  s,
  say,
} from './ui.js';
import { draw, follow, fromWhen, missing, secondsAt, sides, timeAt } from './chart.js';
import { changeOf } from './changes.js';
import { paintOf } from './colors.js';
import { comparePage, linesFor } from './compare.js';
import { lastView } from './nav.js';
import { pinButton } from './pins.js';
import { gapsFor, RANGES, historyOf, limitOf, linesOf, nameOf, titleOf } from './lines.js';

const KINDS = ['memory', 'cpu', 'disk', 'heat', 'time'];
const TITLES = { memory: 'Memory', cpu: 'CPU', disk: 'Disk', heat: 'Temp', time: 'Answer time' };
const FEW = 8;
const MORE = 12;

export function graphsPage(app, id) {
  return id ? comparePage(app, id) : browsePage(app);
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
  const before = lastView();
  let what = kinds.includes(before.what) ? before.what : kept('graph', kinds, kinds[0]);
  let range = before.range || kept('range', RANGES, 'day');
  let shown = before.shown || FEW;
  let open = before.open || ''; // the row that is open
  let data = null;
  let order = before.order || []; // stays the same until you choose something else
  let turn = 0;

  const tabs = h('div', { class: 'ranges', role: 'group', 'aria-label': 'What to show' });
  const spans = h('div', { class: 'ranges', role: 'group', 'aria-label': 'How far back' });
  const list = h('div', { class: 'card rows graph-rows' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const own = h('div');
  const from = h('p', { class: 'small soft from-when' });

  const choose = () => {
    const button = (name, on, press) =>
      h('button', { type: 'button', 'aria-pressed': String(on), 'data-key': 'g-' + name, onclick: press }, name);
    const change = () => {
      order = [];
      open = '';
      shown = FEW;
      choose();
      load();
    };
    const title = (k) => (k === 'time' && isPhone() ? 'Answers' : TITLES[k]);
    tabs.hidden = kinds.length < 2;
    tabs.replaceChildren(
      ...kinds.map((k) =>
        button(title(k), k === what, () => {
          what = k;
          keepHere('graph', k);
          change();
        }),
      ),
    );
    spans.replaceChildren(
      ...RANGES.map((r) =>
        button(big(r), r === range, () => {
          range = r;
          keepHere('range', r);
          change();
        }),
      ),
    );
  };

  async function load() {
    const mine = ++turn;
    const ids = linesOf(app.state, what)
      .filter((l) => l.status !== 'off')
      .map((l) => l.id);
    try {
      const next = ids.length ? await historyOf(what, range, ids) : { lines: {}, what, range };
      if (mine !== turn) return;
      data = next;
      wrong.textContent = '';
    } catch (e) {
      if (mine === turn) wrong.textContent = e.message;
      return;
    }
    paint();
  }

  // What one row says, and how much it needs you.
  function judge(l) {
    const { end, step, lines } = data;
    if (l.now == null) {
      const [word, tone] = STATUS[l.status];
      return { ...l, words: l.status === 'working' ? 'No numbers yet' : word, tone, rank: l.status === 'down' ? 0 : 3 };
    }
    const limit = limitOf(app.state, l.id, data.what);
    if (limit > 0 && l.now > limit)
      return { ...l, words: `Above your alert of ${say(data.what, limit)}`, tone: 'bad', rank: 0 };
    const { words: change, size } = changeOf(data.what, lines[l.id], end, step);
    // One that is newer than the others says it itself.
    const values = lines[l.id];
    const first = values.findIndex((v) => v !== null);
    const since = secondsAt(first, values.length, end, step);
    const isNew = first > values.length * 0.05;
    const words = isNew ? `${change}, since ${values.length * step > 172800 ? day(since) : clock(since)}` : change;
    return { ...l, words, size, tone: size ? 'changed' : 'soft', rank: size ? 1 : 2 };
  }

  function paint() {
    const all = linesOf(app.state, data.what);
    const rows = all.filter((l) => data.lines[l.id]).map(judge);
    const off = all.filter((l) => l.status === 'off');
    if (rows.length !== order.length || rows.some((r) => !order.includes(r.id))) {
      order = rows
        .toSorted((a, b) => a.rank - b.rank || (b.size ?? 0) - (a.size ?? 0) || (b.now ?? -1) - (a.now ?? -1))
        .map((r) => r.id);
    }
    rows.sort((a, b) => order.indexOf(a.id) - order.indexOf(b.id));
    // One scale for all rows, so a small change never looks big.
    const same = sides(
      data.what,
      rows.map((r) => data.lines[r.id]),
      0,
      true,
    );
    const count = rows.length ? data.lines[rows[0].id].length : 0;
    from.textContent = count ? fromWhen(data, count, data.range) : '';
    const focus = focusKey();
    const left = rows.length - shown;
    list.replaceChildren(
      ...(rows.length === 1
        ? [h('div', { class: 'graph-row alone' }, words(rows[0]), number(rows[0])), details(rows[0], all)]
        : rows.slice(0, shown).flatMap((r) => row(r, same, all))),
      ...(left > 0
        ? [
            h(
              'div',
              { class: 'choice' },
              h(
                'button',
                {
                  class: 'link',
                  type: 'button',
                  'data-key': 'more',
                  onclick: () => {
                    shown += MORE;
                    paint();
                  },
                },
                `Show ${Math.min(left, MORE)} more`,
              ),
            ),
          ]
        : []),
      ...(off.length
        ? [
            h(
              'p',
              { class: 'soft off-line' },
              off.length > 3
                ? `${off.length} are off`
                : `${off.map((l) => l.name).join(', ')} ${off.length > 1 ? 'are' : 'is'} off`,
            ),
          ]
        : []),
    );
    if (focus) list.querySelector(`[data-key="${CSS.escape(focus)}"]`)?.focus({ preventScroll: true });
  }

  const words = (r) =>
    h(
      'span',
      { class: 'words' },
      h('span', { class: 'strong' }, r.name),
      h('small', { class: r.tone, style: r.tone === 'changed' && `color: ${paintOf(lookNow().color)}` }, r.words),
    );
  const number = (r) => h('b', { class: 'number' }, r.now == null ? '–' : say(data.what, r.now));

  const colorOf = (r) =>
    r.rank === 0 ? 'var(--bad)' : r.rank === 1 || r.id === open ? paintOf(lookNow().color) : 'var(--bar)';

  function row(r, same, all) {
    const isOpen = r.id === open;
    const chart = !isOpen && s('svg', { class: 'chart', height: 44 });
    if (chart)
      requestAnimationFrame(() =>
        draw(chart, {
          lines: [{ values: data.lines[r.id], color: colorOf(r), fill: lookNow().style }],
          what: data.what,
          end: data.end,
          step: data.step,
          height: 44,
          plain: true,
          sides: same,
          gaps: data.gaps[r.id],
        }),
      );
    return [
      h(
        'button',
        {
          type: 'button',
          class: 'graph-row',
          'aria-expanded': String(isOpen),
          'data-key': 'row-' + r.id,
          onclick: () => {
            open = isOpen ? '' : r.id;
            paint();
          },
        },
        words(r),
        chart || h('span', { class: 'chart' }),
        number(r),
        h('span', { class: 'turn' }, icon('next', 18)),
      ),
      isOpen && details(r, all),
    ].filter(Boolean);
  }

  // The big graph of one row, with times and numbers.
  function details(r, all) {
    const { end, step, downs, gaps } = data;
    const values = data.lines[r.id];
    const chart = s('svg', { class: 'chart', height: isPhone() ? 200 : 240 });
    const moment = h('p', { class: 'soft moment' });
    const thing = app.state.things.find((t) => t.id === r.id.split(':')[0]);
    const show = (at) => {
      moment.replaceChildren(
        at === null
          ? [fromWhen(data, values.length, data.range), graphHint('the graph')].filter(Boolean).join(' ')
          : timeAt(at, values.length, end, step) +
              ': ' +
              (values[at] === null
                ? missing(secondsAt(at, values.length, end, step), thing?.added ?? 0, downs[r.id], gaps[r.id], step)
                : say(data.what, values[at])),
      );
      chart.classList.toggle('pointing', at !== null);
      draw(chart, {
        lines: [{ values, color: colorOf(r), fill: lookNow().style }],
        what: data.what,
        end,
        step,
        height: isPhone() ? 200 : 240,
        filled: true,
        fit: true,
        downs: downs[r.id],
        gaps: gaps[r.id],
        at,
        label: `${big(WHAT[data.what])} of ${r.name} for the last ${data.range}. ${r.words}`,
      });
    };
    follow(chart, show);
    requestAnimationFrame(() => show(null));
    const pin = pinButton(app, data.what, [r.id], data.range);
    const query = `?what=${data.what}&of=${encodeURIComponent(r.id)}`;
    return h(
      'div',
      { class: 'graph-more' },
      chart,
      moment,
      h(
        'div',
        { class: 'links' },
        pin.button,
        h(
          'a',
          { class: 'link', href: '/graphs/new' + query },
          all.length > 1 ? 'Compare with others' : 'Make your own graph',
        ),
        thing && h('a', { class: 'link', href: '/thing/' + thing.id }, `Open ${thing.name}`),
      ),
      pin.full,
    );
  }

  function showOwn() {
    const graphs = app.state.settings.graphs.filter((g) => !g.quick);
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

  const many = kinds.some((k) => linesOf(app.state, k).length > 1);
  el.append(
    h(
      'div',
      { class: 'graphs-head' },
      h('h1', { class: 'head' }, 'Graphs'),
      h('a', { class: 'button', href: '/graphs/new' }, many ? 'Compare' : 'Make your own'),
    ),
    h('div', { class: 'graphs-bar' }, tabs, spans),
    from,
    list,
    wrong,
    own,
  );
  choose();
  const ready = new Promise((done) =>
    requestAnimationFrame(() => {
      showOwn();
      load().then(done);
    }),
  );
  let checked = app.state.checked;
  const fresh = () => {
    if (app.state.checked === checked || list.querySelector('.pointing')) return;
    checked = app.state.checked;
    load();
  };
  return { el, title: 'Graphs', fresh, ready, view: () => ({ what, range, shown, open, order }) };
}

// One of your graphs, small. Press it to open it.
function small(app, g) {
  const chart = s('svg', { class: 'chart gap', height: 130 });
  const from = h('div', { class: 'small soft gap' });
  historyOf(g.what, g.range, g.things)
    .then((d) => {
      const lines = linesFor(app.state, g, d);
      if (!lines.length) return;
      from.textContent = fromWhen(d, lines[0].values.length, g.range);
      draw(chart, {
        lines,
        what: g.what,
        end: d.end,
        step: d.step,
        height: 130,
        filled: true,
        gaps: gapsFor(lines, d),
        fit: g.scale !== 'all',
      });
    })
    .catch(() => {});
  return h(
    'a',
    { class: 'card', href: '/graphs/' + g.id },
    h('div', { class: 'strong' }, titleOf(g, app.state)),
    h('div', { class: 'small soft' }, g.things.map((id) => g.names?.[id] || nameOf(app.state, id, g.what)).join(', ')),
    chart,
    from,
    g.warn && h('div', { class: 'small soft gap' }, `Sends a message ${g.side} ${say(g.what, g.limit)}`),
  );
}
