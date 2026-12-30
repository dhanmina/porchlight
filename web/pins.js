// The graphs that people put on the Overview, up to four.
import { ask, big, h, icon, menuButton, s, say } from './ui.js';
import { draw, follow, fromWhen } from './chart.js';
import { linesFor, momentOf } from './compare.js';
import { MOST, MOST_PINNED, RANGES, gapsFor, historyOf, titleOf } from './lines.js';
import { notSaved, tell } from './toast.js';

const HEIGHT = 150;
const pinnedOf = (state) => state.settings.graphs.filter((g) => g.pin);

// The button beside a graph. One press puts just this graph on the Overview, another one takes it off.
export function pinButton(app, what, things, range) {
  const full = h('p', { class: 'small wrong-text', role: 'alert' });
  const ids = things.slice(0, MOST);
  const thingOf = (id) => id.split(':')[0];
  // The hottest drives change, so then any pinned graph of the same server counts.
  const isMine = (g) =>
    g.pin &&
    g.what === what &&
    (ids.length === 1
      ? g.things.length === 1 && g.things[0] === ids[0]
      : g.quick && g.things.length > 1 && g.things.every((id) => thingOf(id) === thingOf(ids[0])));
  const all = () => app.state.settings.graphs;
  const button = h(
    'button',
    { class: 'button with-icon pin-button', type: 'button', 'data-key': `pin-${what}-${ids[0]}` },
    icon('pin', 20),
    h('span'),
  );
  const show = () => {
    const on = all().some(isMine);
    button.setAttribute('aria-pressed', String(on));
    button.dataset.tip = on ? 'Press to take it off' : 'It shows on your first page';
    button.lastChild.textContent = on ? 'On your Overview' : 'Show on Overview';
  };
  const save = async (graphs, words, action) => {
    button.disabled = true;
    full.textContent = '';
    try {
      await ask('PATCH', 'settings', { graphs });
      await app.refresh();
      tell({ title: words, ...action, key: 'pin' });
    } catch (e) {
      full.textContent = e.message;
    }
    button.disabled = false;
    show();
  };
  const press = () => {
    const before = all();
    if (before.some(isMine)) {
      // A graph that you made yourself stays in Graphs.
      const after = before.filter((g) => !(isMine(g) && g.quick)).map((g) => (isMine(g) ? { ...g, pin: false } : g));
      return save(after, 'The graph is not on your Overview', {
        undo: async () => {
          await ask('PATCH', 'settings', { graphs: before });
          await app.refresh();
          show();
          return 'The graph is on your Overview';
        },
      });
    }
    if (before.filter((g) => g.pin).length >= MOST_PINNED) {
      full.textContent = `Your Overview has space for ${MOST_PINNED} graphs. Take one off first.`;
      return;
    }
    const id = crypto.getRandomValues(new Uint32Array(1))[0].toString(16);
    const mine = { id, what, range, things: ids, warn: false, side: 'above', limit: 0, pin: true, quick: true };
    const words =
      things.length > MOST ? `The ${MOST} hottest are on your Overview now` : 'The graph is on your Overview';
    return save([...before, mine], words, { action: ['Show it', () => app.go('/', { main: true })] });
  };
  button.addEventListener('click', press);
  show();
  return { button, full };
}

// How far back one graph goes. It stays like that, here and on its own page.
export async function farBack(app, g, range) {
  const send = async (to) => {
    const graphs = app.state.settings.graphs.map((x) => (x.id === g.id ? { ...x, range: to } : x));
    await ask('PATCH', 'settings', { graphs });
    await app.refresh();
  };
  const words = (r) => `${titleOf(g, app.state)}: last ${r}`;
  const was = app.state.settings.graphs.find((x) => x.id === g.id)?.range;
  if (was === range) return;
  try {
    await send(range);
  } catch (e) {
    notSaved(e.message);
    return;
  }
  tell({
    key: 'range ' + g.id,
    title: words(range),
    was,
    now: range,
    undo: async (first) => {
      await send(first);
      app.redraw();
      return words(first);
    },
  });
}

export function pinsPart(app) {
  const el = h('div', { class: 'pins' });
  let drawn = '';
  let asked = 0;
  let turn = 0;

  const fill = async (cards) => {
    const mine = ++turn;
    asked = Date.now();
    await Promise.all(
      cards.map(async (card) => {
        const { g, chart, now, number: big, from } = card;
        const d = await historyOf(g.what, g.range, g.things).catch(() => null);
        if (!d || mine !== turn) return;
        const lines = linesFor(app.state, g, d);
        card.show = (at) => {
          // Other words may need less space, and the card must not move because of that.
          if (at !== null) from.style.minHeight ||= from.getBoundingClientRect().height + 'px';
          if (lines.length) {
            const count = lines[0].values.length;
            from.textContent = at === null ? fromWhen(d, count, g.range) : momentOf(app.state, lines, d, at);
          }
          draw(chart, {
            lines,
            what: g.what,
            end: d.end,
            step: d.step,
            height: HEIGHT,
            filled: true,
            gaps: gapsFor(lines, d),
            label: titleOf(g, app.state),
            fit: g.scale !== 'all',
            at,
          });
          const number = (l) => {
            const v = at === null ? l.now : l.values[at];
            return v == null ? '–' : say(g.what, v);
          };
          // One line has its number beside the title. More lines need their names.
          const one = lines.length === 1;
          big.textContent = one ? number(lines[0]) : '';
          now.hidden = one;
          now.replaceChildren(
            ...lines.map((l) =>
              h('span', { style: `color: ${l.color}` }, l.name, ' ', h('b', { class: 'strong' }, number(l))),
            ),
            ...(g.things.length > lines.length
              ? [h('span', { class: 'soft' }, `${g.things.length - lines.length} more`)]
              : []),
          );
        };
        card.show(card.reading.at(lines[0]?.values.length ?? 0, d.end, d.step));
      }),
    );
  };

  let cards = [];
  const paint = () => {
    const graphs = pinnedOf(app.state);
    const look = JSON.stringify([graphs, app.state.settings.look]);
    el.hidden = !graphs.length;
    if (look !== drawn) {
      drawn = look;
      cards = graphs.map((g) => ({
        g,
        chart: s('svg', { class: 'chart', height: HEIGHT }),
        now: h('div', { class: 'small pin-now' }),
        number: h('b', {}),
        from: h('div', { class: 'small soft' }),
        show: (_at) => {},
        reading: null,
      }));
      for (const card of cards) card.reading = follow(card.chart, (at) => card.show(at));
      el.replaceChildren(
        ...cards.map(({ g, chart, now, number, from }) =>
          h(
            'div',
            { class: 'card pin' },
            h(
              'div',
              { class: 'graph-top' },
              h('a', { class: 'pin-title', href: '/graphs/' + g.id }, titleOf(g, app.state)),
              number,
              menuButton(
                [big(g.range), icon('next', 14)],
                RANGES.map((r) => [big(r), () => farBack(app, g, r), r === g.range]),
                'pin-range',
              ),
            ),
            chart,
            now,
            from,
          ),
        ),
      );
      if (cards.length) requestAnimationFrame(() => fill(cards));
      return;
    }
    // Every check would be too much work for nothing, a minute is new enough.
    if (cards.length && Date.now() - asked > 60_000) fill(cards);
  };
  return { el, paint };
}
