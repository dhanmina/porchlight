// A graph of your own: up to 3 lines, with its settings behind the gear at the top right.
import { focusKey, WHAT, ask, big, fromHeat, h, heatUnit, icon, isPhone, lookNow, s, say, toHeat } from './ui.js';
import { backLink, lastView } from './nav.js';
import { connected } from './messages.js';
import { choice, line, select, toggle } from './rows.js';
import { draw, follow, fromWhen, missing, secondsAt, timeAt } from './chart.js';
import { colorHint, nextColor, paintOf, picker } from './colors.js';
import { notSaved, tell } from './toast.js';
import { MOST, MOST_PINNED, RANGES, gapsFor, historyOf, limitOf, linesOf, nameOf, titleOf } from './lines.js';

const START = { memory: 80, cpu: 80, disk: 80, heat: 70, time: 500 };
const THICK = { thin: 1.5, thick: 4 };
const isPercent = (what) => what !== 'heat' && what !== 'time';

// Many fills cover each other, so more than one line starts without them.
function styleOf(g) {
  if (g.things.length === 1) return g.style || lookNow().style;
  return g.style === 'soft' ? 'soft' : 'line';
}

// Two lines never start with the same color, and a line keeps its color when another one goes.
function colorsOf(g) {
  const colors = {};
  for (const x of g.things) if (g.colors?.[x]) colors[x] = g.colors[x];
  for (const x of g.things) colors[x] ??= nextColor(lookNow().color, Object.values(colors));
  return colors;
}

// The time that somebody looks at, and why a line has no number there. That is said once.
export function momentOf(state, lines, data, at) {
  const count = lines[0].values.length;
  const empty = lines.filter((l) => l.values[at] === null);
  const why = Map.groupBy(empty, (l) => {
    const thing = state.things.find((t) => t.id === l.id.split(':')[0]);
    const t = secondsAt(at, count, data.end, data.step);
    return missing(t, thing?.added ?? 0, data.downs[l.id], data.gaps[l.id], data.step);
  });
  const time = timeAt(at, count, data.end, data.step);
  if (why.size === 1 && empty.length === lines.length) return time + ': ' + [...why.keys()][0];
  return time + [...why].map(([word, list]) => `. ${list.map((l) => l.name).join(', ')}: ${word}`).join('');
}

// The lines of a saved graph. Old ones may have 8, then only the highest show.
export function linesFor(state, g, data, all = false) {
  const now = Object.fromEntries(linesOf(state, g.what).map((l) => [l.id, l.now]));
  const there = g.things.filter((id) => data.lines[id]);
  const highest = there.toSorted((a, b) => (now[b] ?? -1) - (now[a] ?? -1)).slice(0, MOST);
  const width = THICK[g.thick] ?? 2.5;
  const colors = colorsOf(g);
  return there
    .filter((id) => all || highest.includes(id))
    .map((id) => ({
      id,
      name: g.names?.[id] || nameOf(state, id, g.what),
      values: data.lines[id],
      now: now[id],
      color: paintOf(colors[id]),
      fill: styleOf(g),
      width,
    }));
}

const segments = (label, options, value, pick) => {
  const group = h(
    'div',
    { class: 'ranges tight', role: 'group', 'aria-label': label },
    options.map(([v, text]) =>
      h(
        'button',
        {
          type: 'button',
          'aria-pressed': String(v === value),
          onclick: (e) => {
            for (const b of group.children) b.setAttribute('aria-pressed', String(b === e.currentTarget));
            pick(v);
          },
        },
        text,
      ),
    ),
  );
  return group;
};
const styles = (single) => [['line', 'Line'], ['soft', 'Soft fill'], ...(single ? [['solid', 'Solid']] : [])];
export const stylePicker = (value, pick) => segments('Style', styles(true), value, pick);

export function comparePage(app, id) {
  const state = () => app.state;
  const kinds = ['memory', 'cpu', 'disk', 'heat', 'time'].filter((w) => linesOf(state(), w).length);
  if (!kinds.length) {
    return {
      title: 'Graphs',
      el: h(
        'div',
        {},
        h('h1', { class: 'head' }, 'Graphs'),
        h('a', { class: 'button', href: '/add' }, 'Add something'),
      ),
    };
  }
  const old = state().settings.graphs.find((x) => x.id === id);
  if (!old && id !== 'new') {
    return {
      title: 'Graphs',
      el: h(
        'div',
        {},
        h('h1', { class: 'head' }, 'This graph is not here any more'),
        h('a', { class: 'button', href: '/graphs' }, 'Go to Graphs'),
      ),
    };
  }

  const highestOf = (what) =>
    linesOf(state(), what)
      .toSorted((a, b) => (b.now ?? -1) - (a.now ?? -1))
      .slice(0, 2)
      .map((l) => l.id);
  const fresh = (what, things = highestOf(what)) => ({
    what,
    range: 'day',
    things,
    warn: false,
    side: 'above',
    limit: START[what],
  });
  const asked = new URLSearchParams(location.search);
  const start = () => {
    const what = kinds.includes(asked.get('what')) ? asked.get('what') : kinds[0];
    const of = asked.get('of');
    if (!linesOf(state(), what).some((l) => l.id === of)) return fresh(what);
    return fresh(what, [...new Set([of, ...highestOf(what)])].slice(0, 2));
  };
  const before = lastView();
  let g = old ? structuredClone(old) : before.g || start();
  let range = before.range || g.range;
  let data = null;
  let at = null; // null is now
  let only = ''; // the name you pressed
  let all = false; // an old graph with more than 3 lines
  let open = before.open ?? !old;
  let pickerOf = ''; // whose colors are open
  let undo = null;
  let turn = 0;
  let timer = null;

  const giveColors = () => {
    if (g.things.length > 1) g.colors = colorsOf(g);
  };
  giveColors();

  // Colors and names save while you choose, so all of it is one card. "Undo" is in the panel.
  const save = async (graphs, card) => {
    try {
      await ask('PATCH', 'settings', { graphs });
      await app.refresh();
      if (card !== null) tell(card ?? { key: 'graph', title: `${titleOf(g, state())}: the graph is saved` });
      return true;
    } catch (e) {
      notSaved(e.message, 'The graph was not saved');
      return false;
    }
  };
  const isReady = () => !g.warn || g.limit > 0;
  const store = (card) => {
    delete g.quick; // you changed it, so now it is your own graph
    clearTimeout(timer);
    timer = null;
    return save(
      state().settings.graphs.map((x) => (x.id === id ? { ...g, id } : x)),
      card,
    );
  };
  // A kept graph saves every change by itself. A new one waits for the button.
  const changed = (keepUndo) => {
    if (!keepUndo) undo = null;
    back.textContent = undo ? 'Undo' : 'Normal colors and style';
    if (!old || !isReady()) return;
    clearTimeout(timer);
    timer = setTimeout(() => store(), 500);
  };

  const title = h('h1', {});
  const spans = h('div', { class: 'ranges', role: 'group', 'aria-label': 'How far back' });
  const when = h('p', { class: 'small soft from-when' });
  const chart = s('svg', { class: 'chart' });
  const names = h('div', { class: 'names' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const guess = h('p', { class: 'small soft' });
  const back = h('button', { class: 'link', type: 'button', onclick: () => normal() }, 'Normal colors and style');
  const gear = h(
    'button',
    {
      class: 'square',
      type: 'button',
      'aria-label': 'Settings of this graph',
      title: 'Settings of this graph',
      onclick: () => {
        open = !open;
        showPanel();
        paint();
      },
    },
    icon('gear'),
  );
  // One press puts a saved graph on the Overview, above the servers.
  const full = h('p', { class: 'small wrong-text', role: 'alert' });
  const showPin = () => {
    const words = g.pin ? 'Take it off your Overview' : 'Show it on your Overview';
    pin.setAttribute('aria-pressed', String(Boolean(g.pin)));
    pin.setAttribute('aria-label', words);
    pin.dataset.tip = words;
    pin.lastChild.textContent = g.pin ? 'On your Overview' : 'Show on Overview';
  };
  const setPin = async (on) => {
    const others = state().settings.graphs.filter((x) => x.pin && x.id !== id).length;
    full.textContent = '';
    if (on && others >= MOST_PINNED) {
      full.textContent = `Your Overview has space for ${MOST_PINNED} graphs. Take one off first.`;
      return;
    }
    const was = g.pin;
    g = { ...g, pin: on };
    if (undo) undo.pin = on;
    showPin();
    const card = { key: 'pin', title: `The graph is ${on ? '' : 'not '}on your Overview` };
    if (await store(on ? { ...card, action: ['Show it', () => app.go('/', { main: true })] } : null)) {
      if (!on) {
        const undo = async () => {
          await setPin(true);
          return 'The graph is on your Overview';
        };
        tell({ ...card, undo });
      }
      return;
    }
    g = { ...g, pin: was };
    showPin();
  };
  const pin = h(
    'button',
    {
      class: 'button with-icon pin-button',
      type: 'button',
      hidden: !old,
      onclick: () => setPin(!g.pin),
    },
    icon('pin', 20),
    h('span'),
  );
  showPin();
  const panel = h('div', { class: 'card panel' });
  const body = h(
    'div',
    { class: 'compare' },
    h(
      'div',
      { class: 'card' },
      h('div', { class: 'compare-top' }, title, h('span', { class: 'buttons' }, pin, gear)),
      full,
      h('div', { class: 'compare-bar' }, spans),
      chart,
      when,
      names,
      wrong,
    ),
    panel,
  );

  const showSpans = () =>
    spans.replaceChildren(
      ...RANGES.map((r) =>
        h(
          'button',
          {
            type: 'button',
            'aria-pressed': String(r === range),
            onclick: () => {
              range = r;
              showSpans();
              load();
              if (!old) g = { ...g, range: r }; // a kept graph only shows it, and saves nothing
            },
          },
          big(r),
        ),
      ),
    );

  // With keep only new numbers came, so what somebody reads stays.
  async function load(keep = false) {
    const mine = ++turn;
    try {
      const next = await historyOf(g.what, range, g.things);
      if (mine !== turn) return;
      data = next;
      at = keep ? reading.at(Object.values(data.lines)[0]?.length ?? 0, data.end, data.step) : null;
      wrong.textContent = '';
    } catch (e) {
      if (mine === turn) wrong.textContent = e.message;
      return;
    }
    paint();
  }

  const alertLine = () => (g.warn ? g.limit : Math.min(...g.things.map((x) => limitOf(state(), x, g.what))));
  const hasLine = () => (g.mark ?? g.warn) && alertLine() > 0;

  function paint() {
    title.textContent = g.name || (old ? titleOf(g, state()) : big(WHAT[g.what]));
    if (!data || data.what !== g.what) return;
    const lines = linesFor(state(), g, data, all);
    if (!lines.length) return;
    const count = lines[0].values.length;
    if (!lines.some((l) => l.id === only)) only = '';
    const valueOf = (l) => {
      const thing = state().things.find((t) => t.id === l.id.split(':')[0]);
      if (at === null) return l.now == null ? (thing?.status === 'off' ? 'off' : '–') : say(g.what, l.now);
      return l.values[at] === null ? '–' : say(g.what, l.values[at]);
    };
    when.textContent = at === null ? fromWhen(data, count, range) : momentOf(state(), lines, data, at);
    draw(chart, {
      lines: lines
        .map((l) => (l.id === only ? { ...l, width: l.width + 1, fill: l.fill === 'line' ? 'soft' : l.fill } : l))
        .sort((a, b) => Number(a.id === only) - Number(b.id === only)),
      what: g.what,
      end: data.end,
      step: data.step,
      height: isPhone() ? (open ? 170 : 230) : 330,
      names: lines.length > 1 && 'only',
      limit: hasLine() ? alertLine() : 0,
      fit: g.scale !== 'all',
      only,
      at,
      gaps: gapsFor(lines, data),
      downs: lines.flatMap((l) => data.downs[l.id].map((d) => ({ ...d, name: l.name }))),
      label: `${big(WHAT[g.what])} of ${lines.map((l) => `${l.name} ${valueOf(l)}`).join(', ')}, last ${range}`,
    });
    names.replaceChildren(
      h(
        'div',
        { class: 'name-row soft small' },
        h('span', {}, ''),
        h('span', {}, 'Highest'),
        h('span', {}, at === null ? 'Now' : 'Then'),
      ),
      ...lines.map((l) => {
        const seen = l.values.filter((v) => v !== null);
        return h(
          'button',
          {
            class: 'name-row',
            type: 'button',
            'aria-pressed': String(l.id === only),
            'data-key': 'n-' + l.id,
            onclick: () => {
              only = only === l.id ? '' : l.id;
              paint();
              names.querySelector(`[data-key="${CSS.escape('n-' + l.id)}"]`)?.focus({ preventScroll: true });
            },
          },
          h('span', {}, h('i', { style: '--mine: ' + l.color }), l.name),
          h('span', { class: 'soft' }, seen.length ? say(g.what, Math.max(...seen)) : '–'),
          h('b', {}, valueOf(l)),
        );
      }),
    );
    const rest = g.things.length - lines.length;
    if (rest > 0)
      names.append(
        h(
          'button',
          {
            class: 'link',
            type: 'button',
            onclick: () => {
              all = true;
              paint();
            },
          },
          `Show ${rest} more`,
        ),
      );
    guess.textContent = guessWords(lines);
  }

  // How often would this alert have come? It helps to pick a good number.
  function guessWords(lines) {
    if (!g.warn) return '';
    if (!isReady()) return 'Type a number first.';
    const hit = (v) => v !== null && v !== undefined && (g.side === 'above' ? v > g.limit : v < g.limit);
    const times = lines.reduce((sum, l) => sum + l.values.filter((v, i) => hit(v) && !hit(l.values[i - 1])).length, 0);
    return (
      `In the last ${range}, you would have had ` +
      (times === 0 ? 'no messages.' : times === 1 ? '1 message.' : times + ' messages.') +
      (times > 5 ? ' That may be too many.' : '')
    );
  }

  const set = (change) => {
    g = { ...g, ...change };
    changed();
    paint();
  };
  // Other lines or another kind: the panel changes too.
  const setLines = (change) => {
    g = { ...g, ...change };
    all = false;
    pickerOf = '';
    giveColors();
    changed();
    showPanel();
    load();
  };
  function normal() {
    if (undo) {
      g = undo;
      undo = null;
    } else {
      undo = g;
      // How it looks goes back, what it does stays.
      const { what, things, warn, side, limit, pin } = g;
      g = { what, things, warn, side, limit, pin, id: g.id, range };
      giveColors();
    }
    range = g.range;
    changed(true);
    showSpans();
    showPanel();
    load();
  }

  // One server or website in the panel: its color, its name in this graph, and a cross.
  function lineRow(x) {
    const real = nameOf(state(), x, g.what);
    const hint = h('p', { class: 'small soft', role: 'status' });
    const dot = h('button', {
      type: 'button',
      class: 'dot',
      'aria-expanded': String(pickerOf === x),
      'data-key': 'dot-' + x,
      onclick: () => {
        pickerOf = pickerOf === x ? '' : x;
        showPanel();
      },
    });
    const show = () => {
      const color = colorsOf(g)[x];
      dot.style.setProperty('--mine', paintOf(color));
      dot.setAttribute('aria-label', 'Color of ' + real);
      const others = g.things.filter((o) => o !== x).map((o) => ({ color: colorsOf(g)[o], name: nameIn(o) }));
      hint.textContent = colorHint(color, others);
    };
    const nameIn = (o) => g.names?.[o] || nameOf(state(), o, g.what);
    show();
    return [
      h(
        'div',
        { class: 'line-row' },
        dot,
        h('input', {
          class: 'field',
          'aria-label': `Name of ${real} in this graph`,
          placeholder: real,
          maxlength: 40,
          value: g.names?.[x] ?? '',
          oninput: (e) => set({ names: { ...g.names, [x]: e.target.value.trim() } }),
        }),
        g.things.length > 1 &&
          h(
            'button',
            {
              type: 'button',
              class: 'square',
              'aria-label': 'Take out ' + real,
              onclick: () => setLines({ things: g.things.filter((o) => o !== x) }),
            },
            icon('close', 18),
          ),
      ),
      pickerOf === x &&
        h(
          'div',
          { class: 'picker-box' },
          picker(real, colorsOf(g)[x], (color) => {
            set({ colors: { ...g.colors, [x]: color } });
            show();
          }),
          hint,
        ),
    ];
  }

  function showPanel() {
    const focus = focusKey();
    body.classList.toggle('open', open);
    gear.setAttribute('aria-expanded', String(open));
    panel.hidden = !open;
    if (!open) return;
    const lines = linesOf(state(), g.what);
    const free = lines
      .filter((l) => !g.things.includes(l.id))
      .sort((a, b) => Number(a.status === 'off') - Number(b.status === 'off'));
    const single = g.things.length === 1;
    panel.replaceChildren(
      ...[
        h('div', { class: 'panel-top' }, h('h2', {}, 'This graph')),
        h(
          'div',
          { class: 'group' },
          line({
            name: 'Name',
            field: h('input', {
              class: 'field',
              maxlength: 40,
              placeholder: titleOf({ ...g, name: '' }, state()),
              value: g.name ?? '',
              oninput: (e) => set({ name: e.target.value }),
            }),
          }),
          kinds.length > 1 &&
            choice({
              name: 'Shows',
              field: select(
                'Shows',
                kinds.map((k) => [k, big(WHAT[k])]),
                g.what,
                (what) => {
                  const same = g.things.filter((x) => linesOf(state(), what).some((l) => l.id === x));
                  setLines({ what, things: same.length ? same : highestOf(what), limit: START[what], warn: false });
                },
              ),
            }),
          g.what !== 'heat' &&
            choice({ name: 'Style', field: segments('Style', styles(single), styleOf(g), (style) => set({ style })) }),
        ),
        h(
          'div',
          { class: 'group' },
          h('h3', {}, 'Lines'),
          g.things.flatMap(lineRow),
          free.length > 0 &&
            (g.things.length < MOST
              ? h(
                  'select',
                  {
                    class: 'field add-line',
                    'aria-label': 'Add another',
                    onchange: (e) => e.target.value && setLines({ things: [...g.things, e.target.value] }),
                  },
                  h('option', { value: '' }, 'Add another'),
                  free.map((l) => h('option', { value: l.id }, l.name + (l.status === 'off' ? ', off' : ''))),
                )
              : h('p', { class: 'small soft' }, `${MOST} is the most, so you can still see each line.`)),
        ),
        h('div', { class: 'group' }, message()),
        moreGroup(),
        endGroup(),
      ].filter(Boolean),
    );
    if (focus) panel.querySelector(`[data-key="${CSS.escape(focus)}"]`)?.focus({ preventScroll: true });
  }

  // What few people need stays closed.
  function moreGroup() {
    const moreOpen = panel.querySelector('details')?.open ?? false;
    const canMark = g.warn || alertLine() > 0;
    return h(
      'details',
      { class: 'group more', open: moreOpen },
      h('summary', {}, 'More'),
      isPercent(g.what) &&
        choice({
          name: 'Scale',
          field: segments(
            'Scale',
            [
              ['', 'Fit the lines'],
              ['all', '0 to 100%'],
            ],
            g.scale ?? '',
            (scale) => set({ scale }),
          ),
        }),
      choice({
        name: 'Line',
        field: segments(
          'Line',
          [
            ['thin', 'Thin'],
            ['', 'Normal'],
            ['thick', 'Thick'],
          ],
          g.thick ?? '',
          (thick) => set({ thick }),
        ),
      }),
      canMark &&
        choice({
          name: 'Show the alert line',
          field: toggle('Show the alert line', g.mark ?? g.warn, (mark) => set({ mark })),
        }),
    );
  }

  function endGroup() {
    return h(
      'div',
      { class: 'group panel-end' },
      old
        ? h(
            'button',
            {
              class: 'link bad',
              type: 'button',
              onclick: async () => {
                clearTimeout(timer);
                timer = null;
                const name = titleOf(g, state());
                const before = state().settings.graphs;
                const card = {
                  title: `${name}: the graph is removed`,
                  undo: async () => {
                    await ask('PATCH', 'settings', { graphs: before });
                    await app.refresh();
                    app.redraw();
                    return `${name}: the graph is back`;
                  },
                };
                if (
                  await save(
                    before.filter((x) => x.id !== id),
                    card,
                  )
                )
                  app.back('/graphs');
              },
            },
            'Remove',
          )
        : h('button', { class: 'button main', type: 'button', onclick: keep }, 'Save'),
      back,
    );
  }

  // A message with your own number. It needs a way to send it.
  function message() {
    if (!connected(state()).length) {
      if (state().settings.noMessages) return null;
      return h(
        'p',
        { class: 'small soft' },
        'It can also send you a message. For that, ',
        h('a', { href: '/settings/messages' }, 'choose how'),
        '.',
      );
    }
    const limit = h('input', {
      type: 'number',
      class: 'field',
      min: 1,
      'aria-label': 'The number',
      inputmode: 'numeric',
      value: Math.round(g.what === 'heat' ? toHeat(g.limit) : g.limit),
      oninput: () => {
        const v = Number(limit.value);
        set({ limit: g.what === 'heat' ? fromHeat(v) : v });
      },
    });
    return [
      choice({
        name: 'Send me a message',
        field: toggle('Send me a message', g.warn, (warn) => {
          set({ warn });
          showPanel();
        }),
      }),
      g.warn &&
        h(
          'div',
          { class: 'alarm-line' },
          h('span', {}, 'When it goes'),
          select(
            'Above or below',
            [
              ['above', 'above'],
              ['below', 'below'],
            ],
            g.side,
            (side) => set({ side }),
          ),
          h(
            'span',
            { class: 'unit' },
            limit,
            h('span', {}, g.what === 'time' ? 'ms' : g.what === 'heat' ? heatUnit() : '%'),
          ),
        ),
      g.warn && guess,
    ];
  }

  async function keep() {
    if (!isReady()) {
      panel.querySelector('[type=number]').focus();
      return;
    }
    const mine = { ...g, id: crypto.getRandomValues(new Uint32Array(1))[0].toString(16) };
    if (await save([mine, ...state().settings.graphs], { title: `${titleOf(g, state())} is in your graphs` }))
      app.finished('/graphs/' + mine.id);
  }

  const reading = follow(chart, (next) => {
    at = next;
    paint();
  });
  showSpans();
  showPanel();
  paint();
  const ready = new Promise((done) => requestAnimationFrame(() => load().then(done)));
  let checked = state().checked;
  return {
    ready,
    view: () => ({ g: old ? null : g, open, range }),
    title: old ? titleOf(g, state()) : 'Compare',
    el: h('div', {}, backLink('/graphs', 'Graphs'), body),
    // A new check came, so the graph moves too.
    fresh: () => {
      if (state().checked === checked) return;
      checked = state().checked;
      load(true);
    },
    leave: () => timer && store(),
  };
}
