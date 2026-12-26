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
import { draw, timeAt } from './chart.js';
import { saver, choice, tall, select, toggle, number, AFTER, wordFor } from './rows.js';

export function thingPage(app, id, more) {
  const el = h('div');
  const page = { el, title: '' };
  let open = more === 'settings';
  let data = null;
  let failed = '';
  let left = false;
  const find = () => app.state.things.find((t) => t.id === id);

  const top = h('div');
  const body = h('div');
  const graphs = h('div');
  const panel = h('div', { class: 'card panel' });
  el.append(top, body);

  const showTop = () => {
    const t = find();
    if (!t) return;
    page.title = t.name;
    const [word, tone] = STATUS[t.status];
    const lasted = (t.status === 'working' || t.status === 'down') && ' for ' + span(app.state.now - t.since);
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
        h(
          'div',
          {},
          h('h1', {}, t.name),
          h(
            'p',
            { class: 'soft' },
            h('b', { class: 'strong ' + tone }, word),
            lasted,
            '. ',
            t.status !== 'working' && t.why ? t.why + ' ' : '',
            t.about && (/[.!?]$/.test(t.about) ? t.about : t.about + '.'),
          ),
        ),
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
    graphs.replaceChildren(...graphsAndEvents(t, data));
  };
  const load = async () => {
    try {
      data = await ask('GET', 'things/' + id);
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
  const timer = setInterval(load, 60000);
  let was = JSON.stringify(find());
  page.fresh = () => {
    const now = JSON.stringify(find());
    if (now === was || el.querySelector('.popup:not([hidden])')) return;
    if (JSON.parse(was).status !== find()?.status) load();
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
    clearInterval(timer);
  };
  return page;
}

function graphsAndEvents(t, data) {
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
          (values[i] === null ? 'no answer' : say(what, values[i]));
        draw(chart, { ...view, at: i });
      };
      chart.addEventListener('pointermove', point);
      chart.addEventListener('pointerdown', point);
      chart.addEventListener('pointerleave', () => {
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
        label: `${big(WHAT[what])} over the last 24 hours, now ${now[what]}`,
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
  return [
    cards.length
      ? h('div', { class: 'card rows' }, cards)
      : h('div', { class: 'card soft' }, 'The graphs start after the first few checks.'),
    cards.length > 0 &&
      h(
        'p',
        { class: 'small soft', style: 'margin: 8px 4px 0' },
        'Graphs show the last 24 hours. ' +
          (matchMedia('(hover: hover)').matches ? 'Move over' : 'Touch') +
          ' them to see each moment.',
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
      tall({ name: 'What it is for', field: text('about') }),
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
