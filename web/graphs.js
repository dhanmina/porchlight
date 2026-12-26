import { h, s, ask, WHAT, big, say, toHeat, fromHeat, heatUnit, lighter } from './ui.js';
import { draw, timeAt, secondsAt, missing } from './chart.js';

const MOST = 8;
const COLORS = Array.from({ length: MOST }, (_, i) => `var(--c${i + 1})`);
const RANGES = ['hour', 'day', 'week', 'month'];
const START = { memory: 80, cpu: 80, disk: 80, heat: 70, time: 500 };

export function graphsPage(app) {
  const el = h('div');
  // A host also has its drives, each with its own line. "pve:1234" is a drive of pve.
  const things = (what) =>
    app.state.things
      .filter((t) => (what === 'time' ? !t.server : t.server && (what !== 'heat' || t.host)))
      .flatMap((t) => [
        what === 'heat' ? { ...t, name: t.name + ' CPU' } : t,
        ...(t.drives || [])
          .filter((d) => !d.gone && d[what] != null)
          .map((d) => ({ id: t.id + ':' + d.id, name: t.name + ': ' + d.name, status: t.status })),
      ]);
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
  const nameOf = (id, kind = g.what) => {
    const [thing, drive] = id.split(':');
    const t = app.state.things.find((x) => x.id === thing);
    if (!t || !drive) return t ? t.name + (kind === 'heat' ? ' CPU' : '') : 'Removed';
    return t.name + ': ' + (t.drives?.find((d) => d.id === drive)?.name ?? 'a drive');
  };
  let g = fresh(kinds[0]);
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
  const slider = h('input', {
    type: 'range',
    class: 'slider',
    min: 0,
    'aria-label': 'Move to any moment',
    oninput: () => {
      at = Number(slider.value) === Number(slider.max) ? null : Number(slider.value);
      paint();
    },
  });
  const readout = h('p', { class: 'readout' });
  let tallest = 0;
  const warn = h('input', {
    type: 'checkbox',
    class: 'tick',
    onchange: () => {
      g.warn = warn.checked;
      paint();
    },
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
  const guess = h('span', { class: 'soft' });
  const keepButton = h('button', { class: 'button main', onclick: () => keep(false) });
  const another = h(
    'button',
    {
      class: 'button',
      onclick: () => {
        g = { ...g, id: undefined };
        show();
      },
    },
    'Make another',
  );
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const kept = h('div', { class: 'kept' });
  const keptTitle = h('h2', { class: 'section' }, 'Graphs you keep');

  el.append(
    h('h1', { class: 'head' }, 'Make a graph'),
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
      slider,
      readout,
      h(
        'div',
        { class: 'alarm' },
        h(
          'div',
          { class: 'alarm-line' },
          h('label', {}, warn, 'Tell me when it goes'),
          side,
          h('span', { class: 'unit' }, limit, unit),
        ),
        h('div', { class: 'alarm-end' }, guess, h('span', { class: 'buttons' }, another, keepButton)),
        wrong,
      ),
    ),
    keptTitle,
    kept,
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
    side.value = g.side;
    limit.value = Math.round(g.what === 'heat' ? toHeat(g.limit) : g.limit);
    unit.textContent = g.what === 'time' ? 'ms' : g.what === 'heat' ? heatUnit() : '%';
    keepButton.textContent = g.id ? 'Save this graph' : 'Keep this graph';
    another.hidden = !g.id;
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
    const lines = ids.map((id) => ({ id, name: nameOf(id), color: color(id), values: data.lines[id] }));
    draw(chart, {
      lines,
      what: g.what,
      end: data.end,
      step: data.step,
      height: innerWidth < 760 ? 220 : 280,
      limit: g.warn ? g.limit : 0,
      at: spot,
      only,
      downs: ids.flatMap((id) => data.downs[id].map((d) => ({ ...d, name: nameOf(id) }))),
      label: `${big(WHAT[g.what])} of ${lines.map((l) => l.name).join(', ')} for the last ${g.range}`,
    });
    const edges = chart.edges || { left: 48, right: 8 };
    slider.max = count - 1;
    slider.value = spot;
    slider.style.width = `calc(100% - ${edges.left + edges.right - 16}px)`;
    slider.style.marginLeft = edges.left - 8 + 'px';
    slider.setAttribute('aria-valuetext', timeAt(spot, count, data.end, data.step));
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
    if (!g.warn) return 'No alert for this graph.';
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
      wrong.textContent = '';
      showKept();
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
    const id = g.id || crypto.getRandomValues(new Uint32Array(1))[0].toString(16);
    const mine = { ...g, id };
    if (await saveAll(g.id ? all.map((x) => (x.id === id ? mine : x)) : [mine, ...all])) {
      g = mine;
      const old = keepButton.textContent;
      keepButton.textContent = 'Saved';
      setTimeout(() => {
        keepButton.textContent = g.id ? 'Save this graph' : old;
      }, 1500);
      another.hidden = false;
    }
  }

  function showKept() {
    const all = app.state.settings.graphs;
    keptTitle.hidden = !all.length;
    kept.replaceChildren(
      ...all.map((k) => {
        const small = s('svg', { class: 'chart gap' });
        ask('GET', `history?what=${k.what}&range=${k.range}&things=${k.things.join(',')}`)
          .then((d) => {
            const lines = k.things
              .filter((id) => d.lines[id])
              .map((id, i) => ({ values: d.lines[id], color: COLORS[i] }));
            if (lines.length)
              draw(small, {
                lines,
                what: k.what,
                end: d.end,
                step: d.step,
                height: 70,
                plain: true,
                label: '',
              });
          })
          .catch(() => {});
        return h(
          'div',
          { class: 'card' },
          h('div', { class: 'strong' }, `${big(WHAT[k.what])}, last ${k.range}`),
          h('div', { class: 'small soft' }, k.things.map((id) => nameOf(id, k.what)).join(', ')),
          small,
          k.warn && h('div', { class: 'small soft gap' }, `Tells you when it goes ${k.side} ${say(k.what, k.limit)}`),
          h(
            'div',
            { class: 'buttons' },
            h(
              'button',
              {
                class: 'button',
                onclick: () => {
                  g = structuredClone(k);
                  at = null;
                  slots = [];
                  show();
                  scrollTo({ top: 0, behavior: 'smooth' });
                },
              },
              'Open',
            ),
            h(
              'button',
              {
                class: 'button',
                style: 'background: none; color: var(--bad)',
                onclick: () => {
                  if (g.id === k.id) {
                    g = { ...g, id: undefined };
                    show();
                  }
                  saveAll(app.state.settings.graphs.filter((x) => x.id !== k.id));
                },
              },
              'Remove',
            ),
          ),
        );
      }),
    );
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
  requestAnimationFrame(() => {
    show();
    showKept();
  });
  let checked = app.state.checked;
  // A new check came, so the graph moves too.
  const moveOn = () => {
    if (app.state.checked === checked || only) return;
    checked = app.state.checked;
    load();
  };
  return { el, title: 'Graphs', fresh: moveOn };
}
