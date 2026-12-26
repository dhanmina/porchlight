import {
  h,
  s,
  icon,
  ask,
  percent,
  ms,
  heat,
  span,
  moment,
  usedOf,
  pauseButton,
  pausedWords,
  scriptCommand,
  kept,
  keepHere,
  lighter,
  sure,
  toHeat,
  fromHeat,
  heatUnit,
  STATUS,
  big,
  say,
  WHAT,
} from './ui.js';
import { draw, timeAt, secondsAt, missing } from './chart.js';
import { saver, choice, tall, select, toggle, number, AFTER, wordFor } from './rows.js';

export function thingPage(app, id, more) {
  const el = h('div');
  const page = { el, title: '' };
  let open = more === 'settings';
  let data = null;
  let failed = '';
  let left = false;
  let range = kept('range', ['hour', 'day'], 'hour'); // the hour moves while you look
  let turn = 0;
  let wide = ''; // the drive that is open
  let allDrives = false;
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
    const [word, tone] = STATUS[t.status];
    const about = t.about && (/[.!?]$/.test(t.about) ? t.about : t.about + '.');
    status.replaceChildren(
      h('b', { class: 'strong ' + tone }, word),
      '. ',
      ...[howLong(app.state, t), about].filter(Boolean).join(' '),
    );
  };
  const showTop = () => {
    const t = find();
    if (!t) return;
    page.title = t.name;
    showStatus();
    top.replaceChildren(
      h(
        'a',
        { class: 'back', href: open && matchMedia('(max-width: 760px)').matches ? '/thing/' + id : '/' },
        icon('back', 20),
        open && matchMedia('(max-width: 760px)').matches ? t.name : 'Overview',
      ),
      h(
        'div',
        { class: 'title' + (open ? ' away' : '') },
        h('div', {}, h('h1', {}, t.name), status),
        h(
          'div',
          { class: 'buttons' },
          ['', id].includes(t.pausedBy ?? '') && pauseButton(id, t.pausedTill, app.refresh),
          h(
            'a',
            {
              class: 'square',
              role: 'button',
              href: open ? '/thing/' + id : `/thing/${id}/settings`,
              'aria-label': 'Settings for ' + t.name,
              title: 'Settings for ' + t.name,
              'aria-expanded': String(open),
            },
            icon('gear'),
          ),
        ),
      ),
    );
  };
  const showBody = () => {
    body.className = open ? 'beside open' : '';
    body.replaceChildren(graphs, ...(open ? [panel] : []));
  };
  const showGraphs = (fresh) => {
    const t = find();
    if (failed) {
      graphs.replaceChildren(h('p', { class: 'wrong-text' }, failed));
      return;
    }
    if (!data || !t) return;
    const pick = (next) => {
      range = next;
      keepHere('range', next);
      load(true);
    };
    const field = graphs.contains(document.activeElement) && document.activeElement;
    if (field && field.matches('input') && !fresh) return; // do not draw over what you type
    const label = field && field.dataset.key;
    graphs.replaceChildren(
      ...graphsAndEvents(t, data, range, pick, () =>
        drivesPart(app, t, data, range, {
          open: wide,
          all: allDrives,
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
    if (label) graphs.querySelector(`[data-key="${CSS.escape(label)}"]`)?.focus();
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
      h('h1', { class: 'head' }, 'Porchlight does not have that any more'),
      h('a', { class: 'button', href: '/' }, 'Go to Overview'),
    );
    return page;
  }
  showTop();
  showBody();
  settingsPanel(app, id, panel, () => load(true));
  load();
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
    left = true;
  };
  return page;
}

// How long it has been like this. A server knows when it started. For a website,
// nobody knows what happened before Porchlight was here.
function howLong(state, t) {
  const why = t.why && !/[.!?]$/.test(t.why) ? t.why + '.' : t.why;
  if (t.status === 'down') return `For ${span(state.now - t.since)}. ${why || ''}`;
  if (t.status === 'paused') {
    const parent = state.things.find((x) => x.id === t.pausedBy);
    const till = pausedWords(t.pausedTill);
    if (t.pausedBy === 'all') return `Everything is, ${till}.`;
    if (parent && parent.id !== t.id) return `Together with ${parent.name}, ${till}.`;
    return big(till) + '.';
  }
  if (t.status !== 'working') return why;
  const backup = t.backup ? ` Last backup ${moment(t.backup)}.` : '';
  if (t.uptime) return `On for ${span(t.uptime)}.${backup}`;
  if (t.since === Math.max(t.added, t.cleared || 0)) return `No problems so far, in ${span(state.now - t.since)}.`;
  return `No problems for ${span(state.now - t.since)}.`;
}

// One graph with its name, the number now, and a line that follows your finger.
function graphCard({ what, name = big(WHAT[what]), now, calm, values, t, data, range, height }) {
  const chart = s('svg', { class: 'chart' });
  const note = h('p', {}, calm);
  const view = {
    lines: [{ values, color: 'var(--good)' }],
    what,
    end: data.end,
    step: data.step,
    height,
    filled: true,
    downs: data.outages,
    label: `${name} for the last ${range}, now ${now}`,
  };
  const point = (e) => {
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
    chart.classList.remove('pointing');
    note.textContent = calm;
    draw(chart, view);
  });
  requestAnimationFrame(() => draw(chart, view));
  return h(
    'div',
    { class: 'graph' },
    h('div', { class: 'graph-top' }, h('span', {}, name), h('b', {}, now)),
    chart,
    note,
  );
}

// The heat of the CPU and of every drive in one graph. Point at a name, and the others fade.
function heatCard(lines, t, data, range) {
  const chart = s('svg', { class: 'chart' });
  const count = lines[0].values.length;
  let at = null;
  let only = null;
  lines.forEach((l, i) => {
    l.color = `var(--c${i + 1})`;
    l.shown = h('b', {}, heat(l.now));
  });
  const when = h('b', {}, 'Now');
  const paint = () => {
    when.textContent = at === null ? 'Now' : timeAt(at, count, data.end, data.step);
    for (const l of lines) {
      const v = at === null ? l.now : l.values[at];
      l.shown.textContent =
        v !== null || at === null
          ? heat(v)
          : missing(secondsAt(at, count, data.end, data.step), t.added, data.outages, data.gaps, data.step);
    }
    draw(chart, {
      lines,
      what: 'heat',
      end: data.end,
      step: data.step,
      height: matchMedia('(max-width: 760px)').matches ? 240 : 280,
      filled: true,
      names: true,
      downs: data.outages,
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
    h('div', { class: 'graph-top' }, h('span', {}, 'Temperature'), when),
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
  );
}

function graphsAndEvents(t, data, range, pick, drives) {
  const now = {
    cpu: percent(t.cpu),
    memory: percent(t.memory),
    disk: percent(t.disk),
    heat: heat(t.heat),
    time: ms(t.ms),
  };
  const cards = ['cpu', 'memory', 'disk', 'heat', 'time']
    .filter((what) => data.graphs[what])
    .map((what) =>
      graphCard({
        what,
        now: now[what],
        calm: noteFor(what, data.graphs[what], t, data),
        values: data.graphs[what],
        t,
        data,
        range,
        height: what === 'time' ? 260 : 170,
      }),
    );
  const hot = (t.drives || []).filter((d) => !d.gone && data.drives?.[d.id]?.heat);
  if (hot.length) {
    const lines = [
      data.graphs.heat && { id: 'cpu', name: 'CPU', now: t.heat, values: data.graphs.heat },
      ...hot.map((d) => ({ id: d.id, name: d.name, now: d.heat, values: data.drives[d.id].heat })),
    ].filter(Boolean);
    if (data.graphs.heat) cards.pop(); // the CPU is one of the lines now
    // More than 8 lines are spaghetti, so only the hottest.
    const hottest = lines.toSorted((a, b) => (b.now ?? 0) - (a.now ?? 0)).slice(0, 8);
    cards.push(
      heatCard(
        lines.filter((l) => hottest.includes(l)),
        t,
        data,
        range,
      ),
    );
  }
  const events = [
    ...data.outages.map((o) => ({
      t: o.start,
      text: o.end ? 'Down for ' + span(o.end - o.start) : 'Went down, and still is',
    })),
    ...data.notes,
  ]
    .sort((a, b) => b.t - a.t)
    .slice(0, 30);
  const shown = (Object.values(data.graphs)[0]?.length || 0) * data.step;
  return [
    cards.length > 0 &&
      h(
        'div',
        { class: 'ranges', role: 'group', 'aria-label': 'How far back' },
        ['hour', 'day'].map((r) =>
          h('button', { 'aria-pressed': String(r === range), 'data-key': r, onclick: () => pick(r) }, big(r)),
        ),
      ),
    cards.length
      ? h('div', { class: 'card rows' }, cards)
      : h('div', { class: 'card soft' }, 'The graphs start after the first few checks.'),
    cards.length > 0 &&
      h(
        'p',
        { class: 'small soft', style: 'margin: 8px 4px 0' },
        (shown < (range === 'day' ? 86000 : 3500) ? `Only the last ${span(shown)} so far. It grows by itself. ` : '') +
          (matchMedia('(hover: hover)').matches ? 'Move over' : 'Touch') +
          ' a graph to see each moment.',
      ),
    ...drives(),
    h('h2', { class: 'section', style: 'margin-top: 28px' }, 'What happened'),
    h(
      'div',
      { class: 'card rows' },
      events.length
        ? events.map((e) => h('div', { class: 'event' }, h('span', {}, e.text), h('span', {}, moment(e.t))))
        : h('div', { class: 'event soft' }, 'Nothing yet'),
    ),
  ].filter(Boolean);
}

function noteFor(what, values, t, data) {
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

function peak(what, values, data) {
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

const KIND = { nvme: 'NVMe SSD', ssd: 'SSD', hdd: 'Hard drive', storage: 'Storage in Proxmox' };

// Every drive has one row. Press it for its graphs and its own numbers.
const FEW = 5;
function drivesPart(app, t, data, range, { open, toggle, again, all, showAll }) {
  const limits = (d) => {
    const mine = t.ownDrives?.[d.id] || {};
    const a = app.state.settings.alerts;
    return {
      mine,
      hot: mine.heat ?? (d.kind === 'hdd' ? a.heatHdd : a.heatNvme),
      full: mine.disk ?? t.own.disk ?? a.disk,
    };
  };
  // What needs you comes first, then the fullest.
  const score = (d) => {
    const { hot, full } = limits(d);
    return (d.gone || d.heat > hot || d.disk > full ? 1000 : 0) + (d.disk ?? 0);
  };
  const list = (t.drives || []).toSorted((a, b) => score(b) - score(a));
  const rest = list.length > FEW + 1 && !all ? list.length : 0;
  const hint =
    t.oldScript || (t.host && t.kind === 'proxmox' && !t.hasScript)
      ? h(
          'p',
          { class: 'small soft', style: 'margin: 8px 4px 0' },
          t.oldScript
            ? 'The script on this server is an old one. Run its command once more, and every drive gets a row here. '
            : 'With a small script, you also see each drive and its temperature. ',
          h('a', { href: `/thing/${t.id}/settings` }, 'Show the command'),
        )
      : null;
  if (!list.length && !hint) return [];
  return [
    h('h2', { class: 'section', style: 'margin-top: 28px' }, 'Drives'),
    list.length > 0 &&
      h(
        'div',
        { class: 'card rows' },
        list.slice(0, rest ? FEW : undefined).map((d) => {
          const { mine, hot, full } = limits(d);
          if (d.gone) return goneDrive(t, d, again);
          const isOpen = open === d.id;
          return h(
            'div',
            { class: 'drive' },
            h(
              'button',
              { type: 'button', 'aria-expanded': String(isOpen), 'data-key': d.id, onclick: () => toggle(d.id) },
              h('span', {}, h('span', { class: 'strong' }, d.name), h('small', {}, KIND[d.kind] || 'Drive')),
              h(
                'span',
                { class: 'full' },
                d.disk === null
                  ? h('small', {}, 'Its space is not known here')
                  : [
                      percent(d.disk) + ' full',
                      h(
                        'div',
                        { class: 'meter' },
                        h('i', {
                          class: d.disk > full && 'high',
                          style: `width: ${Math.max(2, Math.min(100, d.disk))}%`,
                        }),
                      ),
                    ],
              ),
              h('span', { class: 'heat' + (d.heat > hot ? ' bad strong' : '') }, d.heat === null ? '' : heat(d.heat)),
              h('span', { class: 'turn' }, icon('next', 18)),
            ),
            isOpen && driveDetails(app, t, d, data, range, { hot, full, mine, again }),
          );
        }),
        rest > 0 &&
          h(
            'div',
            { class: 'choice' },
            h('button', { class: 'link', type: 'button', onclick: showAll }, `Show all ${rest}`),
          ),
      ),
    hint,
  ];
}

function goneDrive(t, d, again) {
  return h(
    'div',
    { class: 'choice' },
    h(
      'span',
      { class: 'words' },
      h('span', { class: 'strong' }, d.name),
      h('small', { class: 'bad' }, 'Gone. The server does not see it any more.'),
    ),
    h(
      'button',
      {
        class: 'button',
        onclick: async () => {
          await ask('DELETE', `things/${t.id}/drives/${encodeURIComponent(d.id)}`);
          again();
        },
      },
      'I took it out',
    ),
  );
}

function driveDetails(app, t, d, data, range, { hot, full, mine, again }) {
  const lines = data.drives?.[d.id] || {};
  const { word, save } = saver(async (change) => {
    await ask('PATCH', 'things/' + t.id, { ownDrives: { [d.id]: { ...mine, ...change } } });
  });
  const limit = (key, name, value, unit, show, read) =>
    choice({
      name,
      field: number(name, show(value), unit, async (v, f) => (await save({ [key]: read(v) }, f)) && again(), 300),
      note: mine[key] != null && 'Only for this drive',
      back: 'Use the normal number',
      reset: async () => (await save({ [key]: null })) && again(),
    });
  const same = (v) => v;
  const card = (what, name, now, calm) =>
    lines[what] && graphCard({ what, name, now, calm, values: lines[what], t, data, range, height: 150 });
  return h(
    'div',
    { class: 'drive-more' },
    card('disk', 'Space', percent(d.disk), d.total ? usedOf(d.used, d.total) : ''),
    card('heat', 'Temperature', heat(d.heat), lines.heat && peak('heat', lines.heat, data)),
    d.disk !== null && limit('disk', 'Tell me when it is fuller than', full, '%', same, same),
    d.heat !== null &&
      limit(
        'heat',
        'Tell me when it is hotter than',
        hot,
        heatUnit(),
        (v) => Math.round(toHeat(v)),
        (v) => Math.round(fromHeat(v)),
      ),
    word,
  );
}

const ADDRESS = { website: 'Address', port: 'Address and port', ping: 'Address', dns: 'Address' };

function settingsPanel(app, id, panel, cleared, saving) {
  // The word "Saved" stays the same one when the panel is drawn again.
  saving ??= saver(async (change) => {
    await ask('PATCH', 'things/' + id, change);
    await app.refresh();
  });
  const t = app.state.things.find((x) => x.id === id);
  if (!t) return;
  const normal = app.state.settings.alerts;
  const { word, save } = saving;
  const again = () => settingsPanel(app, id, panel, cleared, saving);
  const text = (key) =>
    h('input', { class: 'field', value: t[key] || '', onchange: (e) => save({ [key]: e.target.value }, e.target) });
  // One limit. It follows the number for everything until it gets its own.
  const own = (key, name, help, unit, options) => {
    const show = (v) =>
      options ? wordFor(options, v) : key === 'heat' ? Math.round(toHeat(v)) + ' ' + unit : v + unit;
    const mine = t.own[key] ?? null;
    const value = mine ?? normal[key];
    const change = async (v, field) => {
      if (await save({ own: { [key]: v } }, field)) again();
    };
    const field = options
      ? select(name, options, value, change)
      : number(
          name,
          key === 'heat' ? Math.round(toHeat(value)) : value,
          unit,
          (v, f) => change(key === 'heat' ? Math.round(fromHeat(v)) : v, f),
          key === 'heat' ? 300 : 100,
        );
    return choice({
      name,
      help,
      field,
      note: mine !== null && mine !== normal[key] && 'Only for this one',
      back: 'Go back to ' + show(normal[key]),
      reset: () => change(null),
    });
  };
  const above = (thing) => {
    const seen = [];
    let x = thing;
    while (x?.runsOn && !seen.includes(x.runsOn)) {
      seen.push(x.runsOn);
      x = app.state.things.find((y) => y.id === x.runsOn);
    }
    return seen;
  };
  const hosts = app.state.things.filter(
    (x) =>
      x.id !== id &&
      !above(x).includes(id) &&
      (x.server || x.kind === 'internet' || x.kind === 'ping' || x.id === t.runsOn),
  );
  const parent = app.state.things.find((x) => x.id === t.runsOn);
  const expect = t.expect === 'any' ? 'any' : t.expect ? 'words' : '';
  const wordsRow = tall({
    name: 'The words',
    help: 'Exactly as they are on the page',
    field: h('input', {
      class: 'field',
      value: expect === 'words' ? t.expect : '',
      onchange: (e) => e.target.value.trim() && save({ expect: e.target.value.trim() }, e.target),
    }),
  });
  wordsRow.hidden = expect !== 'words';

  panel.replaceChildren(
    h(
      'div',
      { class: 'panel-top' },
      h('h2', {}, 'Settings for ' + t.name),
      h(
        'span',
        { class: 'buttons' },
        word,
        h('a', { class: 'square', href: '/thing/' + id, 'aria-label': 'Close', title: 'Close' }, icon('close', 20)),
      ),
    ),
    h(
      'div',
      {},
      t.server && [
        own('disk', 'Disk is above', '', '%'),
        own('memory', 'Memory is above', 'For 10 minutes', '%'),
        t.host && t.heat !== null && own('heat', 'CPU is hotter than', '', heatUnit()),
        ((t.drives || []).filter((d) => !d.gone).length > 1 || t.mainDrive) &&
          choice({
            name: 'Drive on the Overview',
            help: 'Another one takes its place when it is too hot or almost full',
            field: select(
              'Drive on the Overview',
              [['', 'The main one'], ...(t.drives || []).filter((d) => !d.gone).map((d) => [d.id, d.name])],
              t.mainDrive || '',
              (v, f) => save({ mainDrive: v }, f),
            ),
          }),
      ],
      own('after', 'Tell me after it is down for', '', '', AFTER),
      t.kind !== 'internet' &&
        choice({
          name: 'Runs on',
          help: parent ? `If ${parent.name} is down, you get one message` : 'Choose it, and one problem is one message',
          field: select(
            'Runs on',
            [['', 'Nothing'], ...hosts.map((x) => [x.id, x.name])],
            t.runsOn || '',
            async (v, f) => {
              if (await save({ runsOn: v }, f)) again();
            },
          ),
        }),
      t.kind !== 'internet' &&
        choice({
          name: 'Okay to be off',
          help: 'Never tell me when this is down',
          field: toggle('Okay to be off', !!t.okayOff, (v, f) => save({ okayOff: v }, f)),
        }),
      choice({
        name: 'Show on Overview',
        field: toggle('Show on Overview', !t.hidden, (v, f) => save({ hidden: !v }, f)),
      }),
      tall({
        name: 'How to fix it',
        help: 'Your own note. It comes with the message.',
        field: h(
          'textarea',
          { class: 'field', rows: 2, maxlength: 1000, onchange: (e) => save({ fix: e.target.value }, e.target) },
          t.fix || '',
        ),
      }),
      tall({ name: 'Name', field: text('name') }),
      tall({ name: 'Note', help: 'If you want, a few words under the name', field: text('about') }),
      ADDRESS[t.kind] && tall({ name: ADDRESS[t.kind], field: text('address') }),
      t.kind === 'website' && [
        choice({
          name: 'It works when',
          field: select(
            'It works when',
            [
              ['', 'the page opens'],
              ['any', 'it answers at all'],
              ['words', 'it has my words'],
            ],
            expect,
            (v, f) => {
              wordsRow.hidden = v !== 'words';
              if (v !== 'words') save({ expect: v }, f);
              else wordsRow.querySelector('input').focus();
            },
          ),
        }),
        wordsRow,
      ],
      t.server && scriptRow(t),
      h(
        'div',
        { class: 'choice' },
        h(
          'button',
          {
            class: 'link',
            onclick: async () => {
              if (
                !(await sure(
                  `Clear the history of ${t.name}?`,
                  'Its graphs, problems and "What happened" start again from now. Its settings stay. This cannot be undone.',
                  'Clear',
                ))
              )
                return;
              await ask('POST', `things/${id}/clear`);
              await app.refresh();
              cleared();
              saving.say('Cleared');
            },
          },
          'Clear history',
        ),
      ),
      t.kind !== 'internet' &&
        h(
          'div',
          { class: 'choice' },
          h(
            'button',
            {
              class: 'link bad',
              onclick: async () => {
                if (
                  !(await sure(
                    `Remove ${t.name}?`,
                    'Its history goes too, and that cannot be undone. The server or website itself is not touched.',
                    'Remove',
                  ))
                )
                  return;
                await ask('DELETE', 'things/' + id);
                await app.refresh();
                app.go('/');
              },
            },
            'Remove from Porchlight',
          ),
        ),
    ),
  );
}

// Proxmox does not know temperatures or the disk of a VM, and other servers only talk through the script.
function scriptRow(t) {
  const isVM = t.kind === 'proxmox' && t.address.startsWith('qemu/');
  const needs = t.host || isVM;
  if (!needs && !t.hasScript) return null; // a container only sees the heat and drives of its host
  const place = h('div');
  const show = async () => {
    const { key } = await ask('POST', `things/${t.id}/script`);
    const small = (text) => h('p', { class: 'small soft gap' }, text);
    place.replaceChildren(
      ...(needs
        ? [small(`Run this on ${t.name}, as root. It sends the numbers every minute.`), scriptCommand(key)]
        : []),
      small('To stop sending, run this one.'),
      scriptCommand(key, 'remove'),
    );
  };
  const [title, text] = !needs
    ? ['The script', 'You do not need it on a container. Proxmox tells its numbers.']
    : isVM
      ? ['Disk', 'Proxmox does not tell how full the disk of a VM is. A small script on it can.']
      : t.kind === 'script'
        ? ['The script', t.oldScript ? 'It is an old one. Run the command again to see your drives.' : '']
        : [
            'Temperature and drives',
            t.oldScript
              ? 'The script is an old one. Run the command again to see your drives.'
              : t.hasScript
                ? 'They come from the script on this server.'
                : 'Proxmox does not tell them. A small script on the server can.',
          ];
  return h(
    'div',
    { class: 'choice tall' },
    h('span', { class: 'strong' }, title),
    text && h('small', { class: 'small soft', style: 'display: block' }, text),
    h(
      'div',
      {},
      h(
        'button',
        { class: 'link', type: 'button', onclick: show },
        t.hasScript || t.kind === 'script' ? 'Show the command' : 'Show me how',
      ),
    ),
    place,
  );
}
