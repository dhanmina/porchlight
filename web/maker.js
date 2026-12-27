// Making a graph of your own, or changing one.
import { h, s, ask, icon, WHAT, big, say, toHeat, fromHeat, heatUnit, lighter } from './ui.js';
import { toggle } from './rows.js';
import { draw, timeAt, secondsAt, missing } from './chart.js';

export const MOST = 8;
export const COLORS = Array.from({ length: MOST }, (_, i) => `var(--c${i + 1})`);
const RANGES = ['hour', 'day', 'week', 'month'];
const START = { memory: 80, cpu: 80, disk: 80, heat: 70, time: 500 };

// With one server that has drives, everybody knows where they are.
const inServer = (state, t) => (state.things.filter((x) => x.drives?.length).length > 1 ? t.name + ': ' : '');

// Everything that has a line for this. "pve:1234" is a drive of pve.
export const linesOf = (state, what) =>
  state.things
    .filter((t) => (what === 'time' ? !t.server : t.server && (what !== 'heat' || t.host)))
    .flatMap((t) => [
      {
        id: t.id,
        name: what === 'heat' ? t.name + ' CPU' : t.name,
        status: t.status,
        now: what === 'time' ? t.ms : t[what],
      },
      ...(t.drives || [])
        .filter((d) => !d.gone && d[what] != null)
        .map((d) => ({ id: t.id + ':' + d.id, name: inServer(state, t) + d.name, status: t.status, now: d[what] })),
    ])
    .filter((l) => what !== 'heat' || l.now != null);

export function nameOf(state, id, what) {
  const [thing, drive] = id.split(':');
  const t = state.things.find((x) => x.id === thing);
  if (!t || !drive) return t ? t.name + (what === 'heat' ? ' CPU' : '') : 'Removed';
  return inServer(state, t) + (t.drives?.find((d) => d.id === drive)?.name ?? 'a drive');
}

export function makerPage(app, id) {
  const el = h('div');
  const things = (what) => linesOf(app.state, what);
  const kinds = Object.keys(WHAT).filter((w) => things(w).length);
  const fresh = (what) => ({
    what,
    range: 'day',
    things: things(what)
      .slice(0, 2)
      .map((t) => t.id),
    warn: false,
    side: 'above',
    limit: START[what],
  });
  const old = app.state.settings.graphs.find((x) => x.id === id);
  let g = old ? structuredClone(old) : fresh(kinds[0]);
  let data = null;
  let at = null; // null is the newest moment
  let only = null; // the line that stands out
  let turn = 0;
  let slots = [];

  const what = h(
    'select',
    {
      class: 'field',
      'aria-label': 'What to show',
      onchange: () => {
        const old = g;
        g = { ...fresh(what.value), id: g.id, range: g.range };
        if (old.things.every((id) => things(g.what).some((t) => t.id === id))) g.things = old.things;
        show();
      },
    },
    kinds.map((w) => h('option', { value: w }, WHAT[w])),
  );
  const range = h(
    'select',
    {
      class: 'field',
      'aria-label': 'How far back',
      onchange: () => {
        g.range = range.value;
        at = null;
        show();
      },
    },
    RANGES.map((r) => h('option', {}, r)),
  );
  const chips = h('div', { class: 'chips' });
  const full = h('p', { class: 'small soft', role: 'status', style: 'margin-top: 8px' });
  const chart = s('svg', { class: 'chart big-chart' });
  const readout = h('p', { class: 'readout' });
  let tallest = 0;
  const warn = toggle('Send me a message', false, (on) => {
    g.warn = on;
    show();
  });
  const side = h(
    'select',
    {
      class: 'field',
      'aria-label': 'Above or below',
      onchange: () => {
        g.side = side.value;
        paint();
      },
    },
    h('option', {}, 'above'),
    h('option', {}, 'below'),
  );
  const limit = h('input', {
    type: 'number',
    class: 'field',
    min: 1,
    'aria-label': 'The number',
    inputmode: 'numeric',
    oninput: () => {
      const v = Number(limit.value);
      g.limit = g.what === 'heat' ? fromHeat(v) : v;
      paint();
    },
  });
  const unit = h('span');
  const guess = h('p', { class: 'small soft' });
  const number = h(
    'div',
    { class: 'alarm-line' },
    h('span', {}, 'When it goes'),
    side,
    h('span', { class: 'unit' }, limit, unit),
  );
  const keepButton = h('button', { class: 'button main', onclick: () => keep() }, 'Save');
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  el.append(
    h('a', { class: 'back', href: '/graphs' }, icon('back', 20), 'Graphs'),
    h('h1', { class: 'head' }, old ? 'Your graph' : 'Make a graph'),
    h(
      'div',
      { class: 'card' },
      h(
        'div',
        { class: 'sentence' },
        h('span', {}, 'Show'),
        what,
        h('span', {}, 'for the last'),
        range,
        h('span', {}, 'of'),
      ),
      chips,
      full,
      chart,
      readout,
      app.state.telegram.connected
        ? h(
            'div',
            { class: 'alarm' },
            h('div', { class: 'choice' }, h('span', { class: 'words strong' }, 'Send me a message'), warn),
            number,
            guess,
          )
        : h(
            'div',
            { class: 'alarm soft' },
            'It can also send you a message. For that, ',
            h('a', { href: '/settings/telegram' }, 'connect Telegram'),
            '.',
          ),
      wrong,
      h(
        'div',
        { class: 'buttons', style: 'margin-top: 16px' },
        keepButton,
        old &&
          h(
            'button',
            {
              class: 'button',
              style: 'background: none; color: var(--bad)',
              onclick: async () => {
                if (await saveAll(app.state.settings.graphs.filter((x) => x.id !== id))) app.go('/graphs');
              },
            },
            'Remove',
          ),
      ),
    ),
  );

  // Each line keeps its color while you add and remove others.
  const color = (id) => {
    slots = slots.map((x) => (g.things.includes(x) ? x : null));
    if (!slots.includes(id)) {
      const free = slots.indexOf(null);
      if (free < 0) slots.push(id);
      else slots[free] = id;
    }
    return COLORS[slots.indexOf(id)];
  };

  const { props: standOut, isHeld } = lighter((id) => {
    only = id;
    paint();
  });

  async function show() {
    tallest = 0;
    what.value = g.what;
    range.value = g.range;
    warn.checked = g.warn;
    number.hidden = guess.hidden = !g.warn;
    side.value = g.side;
    limit.value = Math.round(g.what === 'heat' ? toHeat(g.limit) : g.limit);
    unit.textContent = g.what === 'time' ? 'ms' : g.what === 'heat' ? heatUnit() : '%';
    wrong.textContent = '';
    g.things.forEach(color);
    const isFull = g.things.length === MOST;
    // What is off has nothing to draw, so it goes to the end.
    const list = things(g.what).sort((x, y) => (x.status === 'off') - (y.status === 'off'));
    full.textContent = isFull && list.length > MOST ? MOST + ' lines is the most. Turn one off first.' : '';
    chips.replaceChildren(
      ...list.map((t) => {
        const on = g.things.includes(t.id);
        return h(
          'button',
          {
            class: 'chip',
            'aria-pressed': String(on),
            disabled: !on && isFull,
            style: on ? '--mine: ' + color(t.id) : '',
            ...(on && standOut(t.id)),
            onclick: () => {
              if (isHeld()) return;
              only = null;
              if (on && g.things.length === 1) return;
              g.things = on ? g.things.filter((x) => x !== t.id) : [...g.things, t.id];
              show();
            },
          },
          h('i'),
          t.name,
          t.status === 'off' && h('span', { class: 'off' }, 'off'),
        );
      }),
    );
    await load();
  }

  async function load() {
    const mine = ++turn;
    try {
      const next = await ask('GET', `history?what=${g.what}&range=${g.range}&things=${g.things.join(',')}`);
      if (mine !== turn) return;
      data = next;
      wrong.textContent = '';
    } catch (e) {
      if (mine === turn) wrong.textContent = e.message;
      return;
    }
    paint();
  }

  const valueOf = (l, i, count) => {
    if (l.values[i] !== null) return say(g.what, l.values[i]);
    const thing = app.state.things.find((t) => t.id === l.id.split(':')[0]);
    if (thing?.status === 'off') return 'off';
    return missing(secondsAt(i, count, data.end, data.step), thing?.added ?? 0, data.downs[l.id], data.gaps, data.step);
  };

  function paint() {
    if (!data) return;
    const ids = g.things.filter((id) => data.lines[id]);
    if (!ids.length) return;
    const count = data.lines[ids[0]].length;
    const spot = at === null || at >= count ? count - 1 : at;
    const lines = ids.map((id) => ({
      id,
      name: nameOf(app.state, id, g.what),
      color: color(id),
      values: data.lines[id],
    }));
    draw(chart, {
      lines,
      what: g.what,
      end: data.end,
      step: data.step,
      height: innerWidth < 760 ? 220 : 240,
      limit: g.warn ? g.limit : 0,
      at: spot,
      only,
      downs: ids.flatMap((id) => data.downs[id].map((d) => ({ ...d, name: nameOf(app.state, id, g.what) }))),
      label: `${big(WHAT[g.what])} of ${lines.map((l) => l.name).join(', ')} for the last ${g.range}`,
    });
    // When nothing has a number, the reason is said once.
    const said = lines.map((l) => valueOf(l, spot, count));
    const none = lines.every((l) => l.values[spot] === null) && new Set(said).size === 1;
    readout.replaceChildren(
      h('b', { class: 'strong' }, timeAt(spot, count, data.end, data.step) + ': '),
      h('span', { class: 'soft' }, none ? said[0] : lines.map((l, i) => l.name + ' ' + said[i]).join(', ')),
    );
    // It may grow, but not jump up and down while you move.
    readout.style.minHeight = '';
    tallest = Math.max(tallest, readout.offsetHeight);
    readout.style.minHeight = tallest + 'px';
    guess.textContent = guessWords(lines);
  }

  // How often would this alert have come? It helps to pick a good number.
  function guessWords(lines) {
    if (!g.warn) return '';
    if (!(g.limit > 0)) return 'Type a number first.';
    const hit = (v) => v !== null && v !== undefined && (g.side === 'above' ? v > g.limit : v < g.limit);
    const times = lines.reduce((sum, l) => sum + l.values.filter((v, i) => hit(v) && !hit(l.values[i - 1])).length, 0);
    return (
      `In the last ${g.range}, you would have had ` +
      (times === 0 ? 'no messages.' : times === 1 ? '1 message.' : times + ' messages.') +
      (times > 5 ? ' That may be too many.' : '')
    );
  }

  async function saveAll(graphs) {
    try {
      await ask('PATCH', 'settings', { graphs });
      await app.refresh();
      return true;
    } catch (e) {
      wrong.textContent = e.message;
      return false;
    }
  }
  async function keep() {
    if (g.warn && !(g.limit > 0)) {
      limit.focus();
      return;
    }
    const all = app.state.settings.graphs;
    const mine = { ...g, id: g.id || crypto.getRandomValues(new Uint32Array(1))[0].toString(16) };
    if (await saveAll(old ? all.map((x) => (x.id === id ? mine : x)) : [mine, ...all])) app.go('/graphs');
  }

  chart.addEventListener('pointermove', (e) => {
    if (e.pointerType === 'mouse' && chart.at) {
      at = chart.at(e.clientX - chart.getBoundingClientRect().left);
      paint();
    }
  });
  chart.addEventListener('pointerdown', (e) => {
    if (chart.at) {
      at = chart.at(e.clientX - chart.getBoundingClientRect().left);
      paint();
    }
  });
  chart.addEventListener('pointerleave', () => {
    at = null;
    paint();
  });
  requestAnimationFrame(show);
  let checked = app.state.checked;
  // A new check came, so the graph moves too.
  const moveOn = () => {
    if (app.state.checked === checked || only) return;
    checked = app.state.checked;
    load();
  };
  return { el, title: old ? 'Your graph' : 'Make a graph', fresh: moveOn };
}
