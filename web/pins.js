// The graphs that people put on the Overview, up to four.
import { h, s, say } from './ui.js';
import { draw } from './chart.js';
import { linesFor } from './compare.js';
import { historyOf, titleOf } from './lines.js';

const pinnedOf = (state) => state.settings.graphs.filter((g) => g.pin);

export function pinsPart(app) {
  const el = h('div', { class: 'pins' });
  let drawn = '';
  let asked = 0;
  let turn = 0;

  const fill = async (cards) => {
    const mine = ++turn;
    asked = Date.now();
    await Promise.all(
      cards.map(async ({ g, chart, now }) => {
        const d = await historyOf(g.what, g.range, g.things).catch(() => null);
        if (!d || mine !== turn) return;
        const lines = linesFor(app.state, g, d);
        draw(chart, {
          lines,
          what: g.what,
          end: d.end,
          step: d.step,
          height: 96,
          plain: true,
          fit: g.scale !== 'all',
        });
        now.replaceChildren(
          ...lines.map((l) =>
            h(
              'span',
              { style: `color: ${l.color}` },
              l.name,
              ' ',
              h('b', { class: 'strong' }, l.now == null ? '–' : say(g.what, l.now)),
            ),
          ),
        );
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
        chart: s('svg', { class: 'chart', height: 96 }),
        now: h('div', { class: 'small pin-now' }),
      }));
      el.replaceChildren(
        ...cards.map(({ g, chart, now }) =>
          h('a', { class: 'card pin', href: '/graphs/' + g.id }, h('div', { class: 'strong' }, titleOf(g)), chart, now),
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
