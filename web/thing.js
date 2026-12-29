import {
  ask,
  big,
  graphHint,
  h,
  heat,
  icon,
  isPhone,
  keepHere,
  kept,
  moment,
  ms,
  pausedWords,
  percent,
  span,
  statusOf,
} from './ui.js';
import { pauseButton } from './pause.js';
import { backLink, lastView } from './nav.js';
import { drivesPart } from './drives.js';
import { settingsPanel } from './panel.js';
import { pinButton } from './pins.js';
import { RANGES } from './lines.js';
import { graphCard, heatCard, noteFor } from './cards.js';
import { isKnown, knownWords, tellAgain } from './known.js';

export function thingPage(app, id, more) {
  const el = h('div');
  const page = { el, title: '' };
  let open = more === 'settings';
  let data = null;
  let failed = '';
  let left = false;
  let range = kept('range', RANGES, 'hour'); // the hour moves while you look
  let turn = 0;
  const before = lastView();
  let wide = before.wide || ''; // the drive that is open
  let allDrives = Boolean(before.allDrives);
  let allEvents = Boolean(before.allEvents);
  let narrow = false; // no space for two graphs beside each other
  const find = () => app.state.things.find((t) => t.id === id);

  const top = h('div');
  const body = h('div');
  const graphs = h('div');
  const panel = h('div', { class: 'card panel' });
  el.append(top, body);

  const status = h('p', { class: 'soft' });
  const showStatus = () => {
    const t = find();
    if (!t) return;
    const [word, tone] = statusOf(t);
    const about = t.about && (/[.!?]$/.test(t.about) ? t.about : t.about + '.');
    status.replaceChildren(
      h('b', { class: 'strong ' + tone }, word),
      '. ',
      ...[howLong(app.state, t), about].filter(Boolean).join(' '),
      ...domainWords(t),
    );
  };
  // What you know about is not at the top of the Overview any more, so the way back is here.
  const known = () =>
    app.state.problems
      .filter((p) => p.thing === id && isKnown(p))
      .map((p) =>
        h(
          'div',
          { class: 'card notice known' },
          h('span', {}, h('b', { class: 'strong' }, p.title + '. '), h('span', { class: 'soft' }, knownWords(p))),
          h('button', { class: 'button', type: 'button', onclick: tellAgain(app, p) }, 'Tell me again'),
        ),
      );
  const showTop = () => {
    const t = find();
    if (!t) return;
    page.title = t.name;
    showStatus();
    top.replaceChildren(
      open && isPhone() ? backLink('/thing/' + id, t.name) : backLink('/', 'Overview'),
      h(
        'div',
        { class: 'title' + (open ? ' away' : '') },
        h('div', {}, h('h1', {}, t.name), status),
        h(
          'div',
          { class: 'buttons' },
          ['', id].includes(t.pausedBy ?? '') && pauseButton(id, t.pausedTill, app.refresh, t.name),
          h(
            'a',
            {
              class: 'square',
              role: 'button',
              href: open ? '/thing/' + id : `/thing/${id}/settings`,
              'aria-label': 'Settings for ' + t.name,
              title: 'Settings for ' + t.name,
              'aria-expanded': String(open),
              // On a big screen the settings open beside the graphs, so that is no new page.
              'data-instead': !isPhone(),
            },
            icon('gear'),
          ),
        ),
      ),
      ...known(),
    );
  };
  const showBody = () => {
    body.className = open ? 'beside open' : '';
    body.replaceChildren(graphs, ...(open ? [panel] : []));
    requestAnimationFrame(fitPanel); // the page is not on the screen before that
  };
  // The settings stay on the screen and scroll by themselves, so they end where the window ends.
  const fitPanel = () => {
    const room = innerHeight - Math.max(24, panel.getBoundingClientRect().top) - 24;
    panel.style.maxHeight = isPhone() ? '' : Math.max(240, room) + 'px';
  };
  addEventListener('scroll', fitPanel, { passive: true });
  addEventListener('resize', fitPanel);
  const showGraphs = (fresh) => {
    const t = find();
    if (failed) {
      graphs.replaceChildren(h('p', { class: 'wrong-text' }, failed));
      return;
    }
    if (!data || !t) return;
    narrow = graphs.clientWidth < 760;
    const pick = (next) => {
      range = next;
      keepHere('range', next);
      load(true);
    };
    const active = document.activeElement;
    const field = active instanceof HTMLElement && graphs.contains(active) && active;
    if (field && field.matches('input') && !fresh) return; // do not draw over what you type
    const place = scrollY;
    const label = field && field.dataset.key;
    graphs.replaceChildren(
      ...graphsAndEvents(
        app,
        t,
        data,
        range,
        pick,
        {
          narrow,
          one: kept('graph', Object.keys(TILES), 'cpu'),
          choose: (what) => {
            keepHere('graph', what);
            showGraphs(true);
          },
          allEvents,
          wide, // an open drive needs the whole width
          showEvents: () => {
            allEvents = true;
            showGraphs(true);
          },
        },
        () =>
          drivesPart(app, t, data, range, {
            open: wide,
            all: allDrives,
            narrow,
            redraw: () => showGraphs(true),
            showAll: () => {
              allDrives = true;
              showGraphs(true);
            },
            toggle: (drive) => {
              wide = wide === drive ? '' : drive;
              showGraphs(true);
            },
            again: async () => {
              await app.refresh();
              await load(true);
            },
          }),
      ),
    );
    if (label) graphs.querySelector(`[data-key="${CSS.escape(label)}"]`)?.focus({ preventScroll: true });
    // Safari may move the page when so much of it is new.
    if (scrollY !== place) scrollTo(0, place);
  };
  const load = async (fresh) => {
    const mine = ++turn;
    try {
      const next = await ask('GET', `things/${id}?range=${range}`);
      if (mine !== turn) return;
      data = next;
      failed = '';
    } catch (e) {
      failed = e.message;
    }
    if (!left) showGraphs(fresh);
  };

  if (!find()) {
    el.replaceChildren(
      h('h1', { class: 'head' }, 'This is not in Porchlight any more'),
      h('a', { class: 'button', href: '/' }, 'Go to Overview'),
    );
    return page;
  }
  const size = new ResizeObserver(() => {
    if (graphs.clientWidth && graphs.clientWidth < 760 !== narrow) showGraphs();
  });
  size.observe(graphs);
  showTop();
  showBody();
  settingsPanel(app, id, panel, () => load(true));
  page.ready = load();
  page.view = () => ({ wide, allDrives, allEvents });
  let checked = app.state.checked;
  let was = '';
  page.fresh = () => {
    showStatus();
    // New numbers came: move the graphs, but not while someone points at them.
    if (app.state.checked !== checked && !graphs.querySelector('.pointing, .legend button:hover')) {
      checked = app.state.checked;
      load();
    }
    const now = JSON.stringify({
      ...find(),
      known: app.state.problems.filter((p) => p.thing === id && isKnown(p)).map((p) => [p.id, p.title, p.next]),
      ms: 0,
      cpu: 0,
      memory: 0,
      disk: 0,
      heat: 0,
      memUsed: 0,
      diskUsed: 0,
      uptime: 0,
      drives: 0,
      shown: 0,
    });
    if (now === was || el.querySelector('.popup:not([hidden])')) return;
    was = now;
    showTop();
  };
  page.moved = (path) => {
    if (path !== '/thing/' + id && path !== `/thing/${id}/settings`) return false;
    open = path.endsWith('/settings');
    if (open) settingsPanel(app, id, panel, () => load(true));
    showTop();
    showBody();
    return true;
  };
  page.leave = () => {
    size.disconnect();
    removeEventListener('scroll', fitPanel);
    removeEventListener('resize', fitPanel);
    left = true;
  };
  return page;
}

// When somebody has to renew the name of a website.
function domainWords(t) {
  if (!t.domain) return [];
  const end = new Date(t.domain.end * 1000).toLocaleDateString([], { year: 'numeric', month: 'long', day: 'numeric' });
  const words = t.domain.end
    ? `Domain: until ${end}`
    : `Domain: names with .${t.domain.name.split('.').at(-1)} don't tell when they end`;
  return [h('br'), words];
}

// How long it has been like this. A server knows when it started. For a website,
// nobody knows what happened before Porchlight was here.
function howLong(state, t) {
  const why = t.why && !/[.!?]$/.test(t.why) ? t.why + '.' : t.why;
  if (t.status === 'down') return `For ${span(state.now - t.since)}. ${why || ''}`;
  if (t.status === 'paused') {
    const parent = state.things.find((x) => x.id === t.pausedBy);
    const till = pausedWords(t.pausedTill);
    if (t.pausedBy === 'all') return `Everything is paused ${till}.`;
    if (parent && parent.id !== t.id) return `Together with ${parent.name}, ${till}.`;
    return big(till) + '.';
  }
  if (t.status !== 'working') return why;
  const backup = t.backup ? ` Last backup ${moment(t.backup)}.` : '';
  if (t.uptime) return `On for ${span(t.uptime)}.${backup}`;
  const unseen = t.unseen ? ` Not checked for ${span(t.unseen)}.` : '';
  if (t.since === Math.max(t.added, t.cleared || 0)) {
    if (state.now - t.since < 3600) return t.cleared ? 'Its history starts now.' : 'Just added.';
    return `No problems so far, in ${span(state.now - t.since)}.${unseen}`;
  }
  return `No problems for ${span(state.now - t.since)}.${unseen}`;
}

// The short names on the buttons of a phone.
const TILES = { cpu: 'CPU', memory: 'Memory', disk: 'Disk', heat: 'Temp' };

function graphsAndEvents(app, t, data, range, pick, view, drives) {
  const now = {
    cpu: percent(t.cpu),
    memory: percent(t.memory),
    disk: percent(t.disk),
    heat: heat(t.heat),
    time: ms(t.ms),
  };
  const hot = (t.drives || []).filter((d) => !d.gone && data.drives?.[d.id]?.heat);
  const kinds = ['cpu', 'memory', 'disk', 'heat', 'time'].filter(
    (what) => data.graphs[what] || (what === 'heat' && hot.length),
  );
  // One graph at a time. The buttons have the other numbers, so nothing is hidden.
  const tiles = kinds.length > 1;
  const one = kinds.includes(view.one) ? view.one : kinds[0];
  const height = view.narrow && tiles ? 200 : 260;
  const draw = (what) => {
    if (what !== 'heat' || !hot.length) {
      return graphCard({
        what,
        now: now[what],
        calm: noteFor(what, data.graphs[what], t, data),
        values: data.graphs[what],
        t,
        data,
        range,
        height,
        pin: pinButton(app, what, [t.id], range),
      });
    }
    const lines = [
      data.graphs.heat && { id: 'cpu', name: 'CPU', now: t.heat, values: data.graphs.heat },
      ...hot.map((d) => ({ id: d.id, name: d.name, now: d.heat, values: data.drives[d.id].heat })),
    ].filter(Boolean);
    // More than 8 lines are spaghetti, so only the hottest.
    const hottest = lines.toSorted((a, b) => (b.now ?? 0) - (a.now ?? 0)).slice(0, 8);
    const shown = lines.filter((l) => hottest.includes(l));
    const ids = hottest.map((l) => (l.id === 'cpu' ? t.id : t.id + ':' + l.id));
    return heatCard(shown, t, data, range, height, pinButton(app, what, ids, range), lines.length - shown.length);
  };
  if (hot.length) now.heat = heat(Math.max(t.heat ?? 0, ...hot.map((d) => d.heat ?? 0)));
  const cards = (tiles ? [one] : kinds).map(draw);
  const happenings = [
    ...data.outages.map((o) => ({
      t: o.start,
      text: o.end ? 'Down for ' + span(o.end - o.start) : 'Went down, not back yet',
    })),
    ...data.gaps.filter((g) => g.word).map((g) => ({ t: g.start, text: `${g.word} for ${span(g.end - g.start)}` })),
    ...data.notes,
  ].sort((a, b) => b.t - a.t);
  const events = happenings.slice(0, 100);
  const FEW = 5;
  const few = view.allEvents || events.length <= FEW + 1 ? events : events.slice(0, FEW);
  const disks = drives();
  const happened = [
    h(
      'h2',
      { class: 'section', style: t.kind === 'container' ? 'margin-top: 0' : 'margin-top: 28px' },
      'What happened',
    ),
    h(
      'div',
      { class: 'card rows' },
      events.length
        ? few.map((e) => h('div', { class: 'event' }, h('span', {}, e.text), h('span', {}, moment(e.t))))
        : h('div', { class: 'event soft' }, 'Nothing yet'),
      few.length < events.length &&
        h(
          'div',
          { class: 'choice' },
          h(
            'button',
            { class: 'link', type: 'button', onclick: view.showEvents },
            events.length >= 100 ? 'Show the last 100' : `Show all ${events.length}`,
          ),
        ),
    ),
  ];
  return [
    cards.length > 0 &&
      h(
        'div',
        { class: 'ranges', role: 'group', 'aria-label': 'How far back' },
        RANGES.map((r) =>
          h('button', { 'aria-pressed': String(r === range), 'data-key': r, onclick: () => pick(r) }, big(r)),
        ),
      ),
    cards.length
      ? h(
          'div',
          { class: 'card rows' + (tiles ? ' one' : '') },
          tiles &&
            h(
              'div',
              { class: 'tiles', role: 'group', 'aria-label': 'Which graph' },
              kinds.map((what) =>
                h(
                  'button',
                  {
                    type: 'button',
                    'aria-pressed': String(what === one),
                    'data-key': 'tile-' + what,
                    onclick: () => view.choose(what),
                  },
                  h('span', {}, TILES[what]),
                  h('b', {}, now[what]),
                ),
              ),
            ),
          cards,
        )
      : t.kind !== 'container' && h('div', { class: 'card soft' }, 'The graphs start after the first few checks.'),
    cards.length > 0 && h('p', { class: 'small soft under-graph' }, graphHint('a graph')),
    disks.length && !view.narrow && !view.wide
      ? h('div', { class: 'halves' }, h('div', {}, disks), h('div', {}, happened))
      : [disks, happened],
  ]
    .flat(2)
    .filter(Boolean);
}
