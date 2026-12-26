import {
  h,
  icon,
  mark,
  chevron,
  ask,
  percent,
  ms,
  span,
  heat,
  day,
  moment,
  clock,
  pauseButton,
  pausedWords,
  isForever,
  fromProxmox,
  kept,
  keepHere,
  STATUS,
} from './ui.js';

export function overviewPage(app) {
  const el = h('div');
  const top = h('div');
  const lists = h('div');
  const bar = h('div');
  el.append(top, bar, lists);
  let last = '';
  const again = () => {
    last = '';
    paint();
  };
  const paint = () => {
    const s = app.state;
    // Draw again only when something changed, so nothing jumps under your finger.
    const now = JSON.stringify([
      s.things,
      s.problems,
      s.telegram,
      s.links,
      s.fresh,
      s.unsaved,
      s.lately,
      s.settings,
      app.lost,
    ]);
    if (now !== last && !el.querySelector('.popup:not([hidden])')) {
      last = now;
      const [first, rest] = build(app, again);
      top.replaceChildren(...first);
      lists.replaceChildren(...rest);
      filterBar(app, bar, again);
    }
    subtitle();
  };
  const subtitle = () => {
    const line = el.querySelector('.checked');
    if (!line) return;
    const [text, late] = underTitle(app);
    if (line.textContent !== text) line.textContent = text;
    line.classList.toggle('warn', late);
  };
  paint();
  const tick = setInterval(subtitle, 1000);
  // While you point at a list, its rows stay where they are.
  const pointed = (e) => {
    pointing = e.type === 'pointerleave' && e.pointerType === 'mouse' ? 0 : Date.now();
  };
  for (const name of ['pointermove', 'pointerdown', 'pointerleave']) lists.addEventListener(name, pointed);
  return { el, fresh: paint, leave: () => clearInterval(tick) };
}

// The line under the title. The time of the last check matters only when it is late.
function underTitle(app) {
  const s = app.state;
  if (app.lost) return [app.lost, true];
  if (s.checked <= 0) return ['Checking for the first time', false];
  const now = s.now + (Date.now() - s.got) / 1000;
  const old = now - s.checked;
  if (old > s.settings.often + 60) return [`Last checked ${span(old)} ago`, true];
  const p = headline(s);
  const paused = s.things.filter((t) => t.status === 'paused');
  if (!p && paused.length && !s.settings.paused[''] && !s.problems.length) {
    return [
      `Checked just now. ${paused.length === 1 ? paused[0].name + ' is' : paused.length + ' are'} paused.`,
      false,
    ];
  }
  if (!p) return [s.problems.length ? '' : 'Checked just now', false];
  if (p.kind === 'cert' || p.kind === 'backup') return ['', false];
  return [`For ${span(now - p.start)}. ${p.why && p.kind === 'down' ? p.why : ''}`.trim(), false];
}

// headline is the one problem that the title talks about.
function headline(s) {
  const down = s.problems.filter((p) => p.kind === 'down' || p.kind === 'blind');
  return s.problems.length === 1 ? s.problems[0] : down.length === 1 ? down[0] : null;
}

// What you filter stays while you look at other pages.
const search = { show: 'all', text: '' };

// Sorting. Each list has its own, and it stays on this device. Your own order is the normal one.
const WORST = ['down', 'trying', 'unknown', 'new', 'paused', 'off', 'working'];
const SORTS = {
  servers: {
    name: ['Name', (t) => t.name],
    status: ['Status', (t) => WORST.indexOf(t.status)],
    cpu: ['CPU', (t) => t.cpu],
    memory: ['Memory', (t) => t.memory],
    disk: ['Disk', (t) => t.shown.disk],
  },
  sites: {
    name: ['Name', (t) => t.name],
    status: ['Status', (t) => WORST.indexOf(t.status)],
    ms: ['Answers in', (t) => t.ms],
    downs: ['Problems', (t) => t.downFor],
  },
};
const sorts = { servers: ['', false], sites: ['', false] };
for (const list of Object.keys(SORTS)) {
  const choices = Object.keys(SORTS[list]).flatMap((k) => [k, k + ' back']);
  const [by, back] = kept('sort-' + list, choices, '').split(' ');
  sorts[list] = [by, !!back];
}
const lastOrder = {};
let pointing = 0; // when you last pointed at a list

function sorted(list, things) {
  const [by, back] = sorts[list];
  if (!by) return things;
  const old = lastOrder[list];
  if (Date.now() - pointing < 5000 && old && things.every((t) => old.includes(t.id))) {
    return things.toSorted((a, b) => old.indexOf(a.id) - old.indexOf(b.id));
  }
  const value = SORTS[list][by][1];
  const up = by === 'name' || by === 'status'; // numbers start with the highest
  const next = things.toSorted((a, b) => {
    let x = value(a),
      y = value(b);
    if (x === null || y === null) return (x === null) - (y === null); // no number goes last
    if (typeof x === 'string') return x.localeCompare(y, undefined, { numeric: true }) * (back ? -1 : 1);
    [x, y] = [Math.round(x), Math.round(y)];
    return (x - y) * (up === back ? -1 : 1);
  });
  lastOrder[list] = next.map((t) => t.id);
  return next;
}

function sortBy(list, by, back, again) {
  sorts[list] = [by, back];
  keepHere('sort-' + list, by && by + (back ? ' back' : ''));
  pointing = 0;
  again();
}

// The titles above a list. Press one to sort: once, the other way around, and back to your own order.
function titles(list, again) {
  const [by, back] = sorts[list];
  return h(
    'div',
    { class: 'row names' + (list === 'sites' ? ' site' : '') },
    Object.entries(SORTS[list]).map(([key, [name]]) =>
      h(
        'span',
        {},
        h(
          'button',
          {
            type: 'button',
            'aria-pressed': String(by === key),
            'data-sort': key,
            title: by !== key ? 'Sort by ' + name : back ? 'Back to your own order' : 'Turn it around',
            onclick: (e) => {
              const byKey = e.detail === 0;
              if (by !== key) sortBy(list, key, false, again);
              else sortBy(list, back ? '' : key, !back, again);
              if (byKey) document.querySelector(`.${list} [data-sort=${key}]`)?.focus();
            },
          },
          name,
          by === key &&
            h('i', { class: 'arrow' + (back === (key === 'name' || key === 'status') ? '' : ' up') }, icon('next', 14)),
        ),
      ),
    ),
  );
}

// On a phone there are no titles, so the same choice is a list beside the heading.
function heading(list, name, count, first, again) {
  const [by, back] = sorts[list];
  return h(
    'div',
    { class: 'section with-sort' + (first ? ' first' : '') },
    h('h2', {}, name),
    count > 1 &&
      h(
        'label',
        { class: 'sort' },
        icon('sort', 18),
        h('span', {}, by ? SORTS[list][by][0] : 'Sort'),
        h(
          'select',
          {
            'aria-label': 'Sort ' + name,
            value: by + (back ? ' back' : ''),
            onchange: (e) => {
              const [next, turn] = e.target.value.split(' ');
              sortBy(list, next, !!turn, again);
            },
          },
          h('option', { value: '' }, 'Your own order'),
          Object.entries(SORTS[list]).flatMap(([key, [title]]) => {
            const two = { name: ['A to Z', 'Z to A'], status: ['down first', 'working first'] }[key] || [
              'highest first',
              'lowest first',
            ];
            return two.map((w, i) => h('option', { value: key + (i ? ' back' : '') }, `${title}, ${w}`));
          }),
        ),
      ),
  );
}

const FEW = 6;
const isLong = (s) => s.things.length > FEW;
const inTrouble = (s, t) =>
  ['down', 'trying', 'unknown'].includes(t.status) || s.problems.some((p) => p.thing === t.id);

function fits(s, t) {
  const words = (t.name + ' ' + (t.about || '')).toLowerCase();
  if (search.text && !words.includes(search.text.toLowerCase())) return false;
  return { all: true, trouble: inTrouble(s, t), servers: t.server, apps: !t.server }[search.show];
}

// The bar is drawn once and then only changed, so the search box keeps what you type.
function filterBar(app, bar, changed) {
  const s = app.state;
  bar.hidden = !isLong(s);
  if (bar.hidden) return;
  if (!bar.firstChild) {
    const names = { all: 'All', trouble: 'Problems', servers: 'Servers', apps: 'Apps' };
    const chips = Object.entries(names).map(([id, name]) =>
      h(
        'button',
        {
          class: 'chip',
          'data-show': id,
          onclick: () => {
            search.show = id;
            changed();
          },
        },
        name,
      ),
    );
    const field = h('input', {
      class: 'field',
      type: 'search',
      'aria-label': 'Search by name',
      placeholder: 'Search',
      value: search.text,
      oninput: () => {
        search.text = field.value.trim();
        changed();
      },
    });
    bar.append(h('div', { class: 'filter' }, chips, h('label', { class: 'search' }, icon('search', 20), field)));
  }
  const count = s.things.filter((t) => inTrouble(s, t)).length;
  for (const chip of bar.querySelectorAll('.chip')) {
    chip.setAttribute('aria-pressed', String(chip.dataset.show === search.show));
    if (chip.dataset.show === 'trouble') chip.textContent = 'Problems' + (count ? ` (${count})` : '');
  }
}

function build(app, again) {
  const s = app.state;
  const all = s.things.filter((t) => !t.hidden || t.status === 'down');
  const seen = isLong(s) ? all.filter((t) => fits(s, t)) : all;
  const servers = sorted(
    'servers',
    seen.filter((t) => t.server),
  );
  const sites = sorted(
    'sites',
    seen.filter((t) => !t.server),
  );
  const off = s.settings.paused[''] > s.now;
  const away = s.things.length - all.length;
  const down = s.problems.filter((p) => p.kind === 'down' || p.kind === 'blind');
  const only = s.things.length === 1;
  let title = 'Everything is working';
  if (app.lost) title = 'Porchlight does not answer';
  else if (headline(s)) title = headline(s).title;
  else if (s.problems.length) title = s.problems.length + ' things need you';
  else if (off) title = 'Everything is paused';
  else if (s.checked <= 0) title = 'Having a first look';
  const first = [
    h(
      'div',
      { class: 'hero' },
      mark(68, app.lost ? 'wait' : down.length ? 'off' : 'on'),
      h('div', {}, h('h1', {}, title), h('p', { class: 'checked' })),
    ),
    s.problems.length > 0 &&
      h(
        'div',
        { class: 'trouble' },
        s.problems.map((p) => problemCard(app, p, p !== headline(s))),
      ),
    pauses(app),
    notice(s),
    freshGuests(app),
    unsaved(app),
    links(app),
  ];
  const rest = [
    servers.length > 0 && [
      heading('servers', 'Servers', servers.length, true, again),
      h(
        'div',
        { class: 'list servers' },
        titles('servers', again),
        servers.map((t) => serverRow(s, t)),
      ),
    ],
    sites.length > 0 && [
      heading('sites', 'Websites and services', sites.length, !servers.length, again),
      h(
        'div',
        { class: 'list sites' },
        titles('sites', again),
        sites.map((t) => siteRow(s, t)),
      ),
    ],
    only &&
      h(
        'div',
        { class: 'card gap notice' },
        h(
          'div',
          {},
          h('h2', {}, 'Now add your own'),
          h('p', { class: 'soft' }, 'Servers, apps, websites, or anything else on your network.'),
        ),
        h('a', { class: 'button main', href: '/add' }, 'Add something'),
      ),
    !seen.length &&
      h('p', { class: 'card soft' }, search.text ? `Nothing is called “${search.text}”.` : 'Nothing here.'),
    s.settings.overview.lately && s.lately.length > 0 && !search.text && search.show === 'all' && lately(s),
    away > 0 &&
      h(
        'p',
        { class: 'soft small gap' },
        away + ' hidden. ',
        h('a', { href: '/settings/overview' }, 'Show or move things'),
      ),
  ];
  return [first.flat().filter(Boolean), rest.flat().filter(Boolean)];
}

// A pause without an end is easy to forget, so it stays on the page.
function pauses(app) {
  const s = app.state;
  const all = s.settings.paused[''] > s.now;
  const list = all
    ? [{ id: '', name: 'Everything', till: s.settings.paused[''] }]
    : s.things
        .filter((t) => isForever(s.settings.paused[t.id] || 0))
        .map((t) => ({ id: t.id, name: t.name, till: s.settings.paused[t.id] }));
  if (!list.length) return null;
  return h(
    'div',
    { class: 'card rows offers' },
    list.map((p) =>
      h(
        'div',
        { class: 'choice' },
        h(
          'span',
          { class: 'words' },
          h('span', { class: 'strong' }, p.name + ' is paused'),
          h('small', {}, `No messages ${pausedWords(p.till)}`),
        ),
        pauseButton(p.id, p.till, app.refresh),
      ),
    ),
  );
}

// The last things that happened, so you know what went on while you slept.
function lately(s) {
  const today = day(s.now);
  const yesterday = day(s.now - 86400);
  const when = (t) =>
    day(t) === today ? 'Today, ' + clock(t) : day(t) === yesterday ? 'Yesterday, ' + clock(t) : moment(t);
  const line = (e) => [h('span', {}, e.text), h('span', {}, when(e.t))];
  return [
    h('h2', { class: 'section' }, 'Lately'),
    h(
      'div',
      { class: 'card rows' },
      s.lately.map((e) =>
        e.thing
          ? h('a', { class: 'event', href: '/thing/' + e.thing }, line(e))
          : h('div', { class: 'event' }, line(e)),
      ),
    ),
  ];
}

// These are in no backup job. It only asks people who have backup jobs.
function unsaved(app) {
  const list = app.state.unsaved
    .map((u) => ({ ...u, name: app.state.things.find((t) => t.id === u.thing)?.name }))
    .filter((u) => u.name);
  if (!list.length) return null;
  const names = list.map((u) => u.name);
  const all = names.length > 1 ? names.slice(0, -1).join(', ') + ' and ' + names.at(-1) : names[0];
  const last =
    list.length > 1
      ? ''
      : list[0].last
        ? `Its last backup is from ${moment(list[0].last)}. `
        : 'It has no backup from the last month. ';
  return h(
    'div',
    { class: 'card rows offers' },
    h(
      'div',
      { class: 'choice' },
      h(
        'span',
        { class: 'words' },
        h('span', { class: 'strong' }, `${all} ${names.length > 1 ? 'are' : 'is'} in no backup job`),
        h(
          'small',
          {},
          last + 'Add it in Proxmox: Datacenter, then Backup.'.replace('it', names.length > 1 ? 'them' : 'it'),
        ),
      ),
      h(
        'button',
        { class: 'button', onclick: press(app, () => ask('POST', 'no', { backup: list.map((u) => u.thing) })) },
        'That is okay',
      ),
    ),
  );
}

function notice(s) {
  if (s.things.length === 1) return null;
  if (!s.telegram.connected) {
    return h(
      'div',
      { class: 'card notice' },
      h(
        'span',
        {},
        h('b', { class: 'strong' }, 'Porchlight cannot send you messages yet. '),
        h('span', { class: 'soft' }, 'Connect Telegram and it will.'),
      ),
      h('a', { class: 'button', href: '/settings/telegram' }, 'Connect Telegram'),
    );
  }
  if (s.telegram.error) {
    return h(
      'div',
      { class: 'card notice' },
      h(
        'span',
        {},
        h('b', { class: 'strong' }, 'Telegram is not working. '),
        h('span', { class: 'soft' }, s.telegram.error),
      ),
      h('a', { class: 'button', href: '/settings/telegram' }, 'Look at Telegram'),
    );
  }
  return null;
}

// press runs what a button does. If it fails, the button says why.
const press = (app, work) => async (e) => {
  const button = e.currentTarget;
  button.disabled = true;
  try {
    await work();
    await app.refresh();
  } catch (err) {
    button.parentElement.after(h('p', { class: 'wrong-text', role: 'alert' }, err.message));
  }
  button.disabled = false;
};

// Something new is in Proxmox. Never add it without asking.
function freshGuests(app) {
  const list = app.state.fresh;
  if (!list.length) return null;
  const TYPE = { lxc: 'container', qemu: 'VM', node: 'host' };
  return h(
    'div',
    { class: 'card rows offers' },
    list.map((g) =>
      h(
        'div',
        { class: 'choice' },
        h(
          'span',
          { class: 'words' },
          h('span', { class: 'strong' }, 'New in Proxmox: ' + (g.name || g.ref)),
          h('small', {}, `A ${TYPE[g.type]}${g.up ? '' : ', off now'}. Watch it?`),
        ),
        h(
          'span',
          { class: 'buttons' },
          h(
            'button',
            { class: 'button', onclick: press(app, () => ask('POST', 'things', [fromProxmox(g)])) },
            'Watch it',
          ),
          h('button', { class: 'button plain', onclick: press(app, () => ask('POST', 'no', { guest: g.ref })) }, 'No'),
        ),
      ),
    ),
  );
}

// Apps that seem to run on a server, but are not linked to it.
function links(app) {
  const servers = Map.groupBy(app.state.links, (l) => l.server);
  if (!servers.size) return null;
  const nameOf = (id) => app.state.things.find((t) => t.id === id)?.name;
  return h(
    'div',
    { class: 'card rows offers' },
    [...servers].map(([server, list]) => {
      const names = list.map((l) => nameOf(l.thing));
      const all = names.length > 1 ? names.slice(0, -1).join(', ') + ' and ' + names.at(-1) : names[0];
      return h(
        'div',
        { class: 'choice' },
        h(
          'span',
          { class: 'words' },
          h(
            'span',
            { class: 'strong' },
            `${all} ${names.length > 1 ? 'look like they are' : 'looks like it is'} on ${nameOf(server)}`,
          ),
          h(
            'small',
            {},
            `Link ${names.length > 1 ? 'them' : 'it'}, and you get one message when ${nameOf(server)} goes down`,
          ),
        ),
        h(
          'span',
          { class: 'buttons' },
          h(
            'button',
            {
              class: 'button',
              onclick: press(app, async () => {
                for (const l of list) await ask('PATCH', 'things/' + l.thing, { runsOn: server });
              }),
            },
            'Link',
          ),
          h(
            'button',
            { class: 'button plain', onclick: press(app, () => ask('POST', 'no', { link: list.map((l) => l.thing) })) },
            'No',
          ),
        ),
      );
    }),
  );
}

function problemCard(app, p, named) {
  const thing = app.state.things.find((t) => t.id === p.thing);
  const know = press(app, () => ask('POST', `problems/${p.id}/know`));
  if (p.known) {
    return h(
      'div',
      { class: 'problem is-known' },
      h(
        'span',
        {},
        h('b', { class: 'strong' }, 'You know about ' + p.name + '. '),
        h('span', { class: 'soft' }, 'No more reminders.'),
      ),
      h(
        'span',
        { class: 'buttons' },
        thing && h('a', { class: 'button', href: '/thing/' + p.thing }, 'See details'),
        h('button', { class: 'button plain', onclick: know }, 'Undo'),
      ),
    );
  }
  return h(
    'section',
    { class: 'problem' + (p.kind === 'down' || p.kind === 'blind' ? ' is-down' : '') },
    named && h('h2', {}, p.title),
    p.lines.filter((line) => named || line !== p.why).map((line) => h('p', {}, line)),
    p.fix && h('p', { class: 'note' }, h('b', { class: 'strong' }, 'Your note: '), p.fix),
    h(
      'div',
      { class: 'buttons' },
      thing && h('a', { class: 'button', href: '/thing/' + p.thing }, 'See details'),
      h('button', { class: 'button', title: 'No more reminders about this', onclick: know }, 'I know'),
      thing?.turnedOff &&
        h(
          'button',
          {
            class: 'button',
            title: 'Never tell me when this is off',
            onclick: press(app, () => ask('PATCH', 'things/' + p.thing, { okayOff: true })),
          },
          'It is okay to be off',
        ),
      thing && pauseButton(p.thing, 0, app.refresh),
    ),
  );
}

function meter(value, high, hot, tooHot, note) {
  if (value === null && !note) return h('span', { class: 'wide soft' }, '–');
  return h(
    'span',
    { class: 'wide' },
    percent(value),
    hot !== null && hot !== undefined && h('span', { class: 'degrees' + (tooHot ? ' bad' : '') }, heat(hot)),
    h(
      'div',
      { class: 'meter' },
      h('i', { class: high && 'high', style: `width: ${Math.max(2, Math.min(100, value))}%` }),
    ),
    note && h('div', { class: 'drive-note' + (tooHot || high ? ' bad' : '') }, note),
  );
}

const chip = (t) => {
  const [word, tone] = STATUS[t.status];
  return h('span', { class: 'status ' + tone }, word);
};

function serverRow(s, t) {
  const a = s.settings.alerts;
  const show = s.settings.overview.heat;
  const [cpuHeat, usual] = show ? [t.heat, t.shown.heat] : [null, null];
  // Another drive than the main one shows only when it needs you, so it says its name.
  const { name, full, hot } = t.shown;
  const note = name && `${hot ? 'Too hot' : full === 'yes' ? 'Too full' : 'Almost full'}: ${name}`;
  const driveHeat = hot ? t.shown.heat : usual;
  const short = [
    ['CPU', t.cpu, cpuHeat],
    ['memory', t.memory],
    [name ? 'disk ' + name : 'disk', t.shown.disk, driveHeat],
  ]
    .filter(([, v]) => v !== null)
    .map(([n, v, hot]) => n + ' ' + percent(v) + (hot ? ' ' + heat(hot) : ''))
    .join(', ');
  return h(
    'a',
    { class: 'row', href: '/thing/' + t.id },
    h(
      'span',
      {},
      h('span', { class: 'strong' }, t.name),
      t.about && h('div', { class: 'small soft about' }, t.about),
      h('span', { class: 'short' }, short || (t.status === 'off' ? t.about : t.why || t.about)),
    ),
    chip(t),
    meter(t.cpu, false, cpuHeat, t.hot),
    meter(t.memory, t.memory > (t.own.memory ?? a.memory)),
    meter(t.shown.disk, full === 'yes', driveHeat, hot, note),
    chevron(),
  );
}

// "None in 5 days", or how often it was down. It looks back 30 days, or less when it is new here.
function problemWords(s, t) {
  if (t.downs === 1) return 'Down once, ' + span(t.downFor);
  if (t.downs) return `Down ${t.downs} times, ${span(t.downFor)} in all`;
  const days = Math.min(30, Math.floor((s.now - Math.max(t.added, t.cleared || 0)) / 86400));
  return days < 1 ? 'None so far' : `None in ${days} day${days === 1 ? '' : 's'}`;
}

function siteRow(s, t) {
  return h(
    'a',
    { class: 'row site', href: '/thing/' + t.id },
    h('span', { class: 'strong' }, t.name),
    chip(t),
    h('span', { hidden: t.status !== 'working' && matchMedia('(max-width: 760px)').matches }, ms(t.ms)),
    h('span', { class: 'wide' + (t.downs ? '' : ' soft') }, problemWords(s, t)),
    chevron(),
  );
}
