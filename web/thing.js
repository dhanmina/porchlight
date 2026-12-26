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
  clock,
  usedOf,
  quietButton,
  sure,
  command,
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

// Hour moves while you look, so it is the first one. Your own choice stays on this device.
function remembered() {
  try {
    return localStorage.getItem('range') === 'day' ? 'day' : 'hour';
  } catch {
    return 'hour';
  }
}

export function thingPage(app, id, more) {
  const el = h('div');
  const page = { el, title: '' };
  let open = more === 'settings';
  let data = null;
  let failed = '';
  let left = false;
  let range = remembered();
  let turn = 0;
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
          quietButton(id, t.quietTill, app.refresh),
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
  const showGraphs = () => {
    const t = find();
    if (failed) {
      graphs.replaceChildren(h('p', { class: 'wrong-text' }, failed));
      return;
    }
    if (!data || !t) return;
    const pick = (next) => {
      range = next;
      try {
        localStorage.setItem('range', next);
      } catch {}
      load();
    };
    const typing = graphs.contains(document.activeElement);
    graphs.replaceChildren(...graphsAndEvents(t, data, range, pick));
    if (typing) graphs.querySelector('.ranges [aria-pressed=true]')?.focus();
  };
  const load = async () => {
    const mine = ++turn;
    try {
      const next = await ask('GET', `things/${id}?range=${range}`);
      if (mine !== turn) return;
      data = next;
      failed = '';
    } catch (e) {
      failed = e.message;
    }
    if (!left) showGraphs();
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
  settingsPanel(app, id, panel);
  load();
  let checked = app.state.checked;
  let was = '';
  page.fresh = () => {
    showStatus();
    // New numbers came: move the graphs, but not while someone points at them.
    if (app.state.checked !== checked && !graphs.querySelector('.pointing')) {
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
    });
    if (now === was || el.querySelector('.popup:not([hidden])')) return;
    was = now;
    showTop();
  };
  page.moved = (path) => {
    if (path !== '/thing/' + id && path !== `/thing/${id}/settings`) return false;
    open = path.endsWith('/settings');
    if (open) settingsPanel(app, id, panel);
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
  if (t.status !== 'working') return why;
  if (t.uptime) return `On for ${span(t.uptime)}.`;
  if (t.since === t.added) return `No problems since you added it, ${span(state.now - t.added)} ago.`;
  return `No problems for ${span(state.now - t.since)}.`;
}

function graphsAndEvents(t, data, range, pick) {
  const now = {
    cpu: percent(t.cpu),
    memory: percent(t.memory),
    disk: percent(t.disk),
    heat: heat(t.heat),
    time: ms(t.ms),
  };
  const cards = ['cpu', 'memory', 'disk', 'heat', 'time']
    .filter((what) => data.graphs[what])
    .map((what) => {
      const values = data.graphs[what];
      const chart = s('svg', { class: 'chart' });
      const note = h('p');
      const calm = noteFor(what, values, t, data);
      note.textContent = calm;
      const point = (e) => {
        const i = chart.at(e.clientX - chart.getBoundingClientRect().left);
        note.textContent =
          timeAt(i, values.length, data.end, data.step) +
          ': ' +
          (values[i] === null
            ? missing(secondsAt(i, values.length, data.end, data.step), t.added, data.outages)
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
      const view = {
        lines: [{ values, color: 'var(--good)' }],
        what,
        end: data.end,
        step: data.step,
        height: 84,
        plain: true,
        downs: data.outages,
        label: `${big(WHAT[what])} for the last ${range}, now ${now[what]}`,
      };
      requestAnimationFrame(() => draw(chart, view));
      return h(
        'div',
        { class: 'graph' },
        h('div', { class: 'graph-top' }, h('span', {}, big(WHAT[what])), h('b', {}, now[what])),
        chart,
        note,
      );
    });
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
          h('button', { 'aria-pressed': String(r === range), onclick: () => pick(r) }, big(r)),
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

const ADDRESS = { website: 'Address', port: 'Address and port', ping: 'Address', dns: 'Address' };

function settingsPanel(app, id, panel, saving) {
  // The word "Saved" stays the same one when the panel is drawn again.
  saving ??= saver(async (change) => {
    await ask('PATCH', 'things/' + id, change);
    await app.refresh();
  });
  const t = app.state.things.find((x) => x.id === id);
  if (!t) return;
  const normal = app.state.settings.alerts;
  const { word, save } = saving;
  const again = () => settingsPanel(app, id, panel, saving);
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
        (t.heat !== null || t.own.heat) && own('heat', 'Temperature is above', '', heatUnit()),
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

// Proxmox does not know temperatures, and other servers only talk through the script.
function scriptRow(t) {
  const place = h('div');
  const show = async () => {
    const { key } = await ask('POST', `things/${t.id}/script`);
    place.replaceChildren(
      h('p', { class: 'small soft gap' }, `Run this on ${t.name}, as root. It sends the numbers every minute.`),
      command(`curl -fsS ${location.origin}/script/${key} | sh -s install`),
      h(
        'p',
        { class: 'small soft', style: 'margin-top: 8px' },
        'No curl? Use wget -qO- instead of curl -fsS. To stop, write remove instead of install.',
      ),
    );
  };
  if (t.kind === 'script') {
    return h(
      'div',
      { class: 'choice tall' },
      h('span', { class: 'strong' }, 'The script'),
      h('div', {}, h('button', { class: 'link', type: 'button', onclick: show }, 'Show the command again')),
      place,
    );
  }
  return h(
    'div',
    { class: 'choice tall' },
    h('span', { class: 'strong' }, 'Temperature'),
    h(
      'small',
      { class: 'small soft', style: 'display: block' },
      t.heat !== null
        ? 'Comes from the script on this server.'
        : 'Proxmox does not tell it. A small script on the server can.',
    ),
    h(
      'div',
      {},
      h(
        'button',
        { class: 'link', type: 'button', onclick: show },
        t.hasScript ? 'Show the command again' : 'Show me how',
      ),
    ),
    place,
  );
}
