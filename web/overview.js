import { h, icon, mark, chevron, ask, percent, ms, span, quietButton, fromProxmox, STATUS } from './ui.js';

export function overviewPage(app) {
  const el = h('div');
  const top = h('div');
  const lists = h('div');
  const bar = h('div');
  el.append(top, bar, lists);
  let last = '';
  const paint = () => {
    const s = app.state;
    // Draw again only when something changed, so nothing jumps under your finger.
    const now = JSON.stringify([s.things, s.problems, s.telegram, s.links, s.fresh, app.lost]);
    if (now !== last && !el.querySelector('.popup:not([hidden])')) {
      last = now;
      const [first, rest] = build(app);
      top.replaceChildren(...first);
      lists.replaceChildren(...rest);
      filterBar(app, bar, () => {
        last = '';
        paint();
      });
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
  if (!p) return [s.problems.length ? '' : 'Checked just now', false];
  if (p.kind === 'cert') return ['', false];
  return [`For ${span(now - p.start)}. ${p.why && p.kind === 'down' ? p.why : ''}`.trim(), false];
}

// headline is the one problem that the title talks about.
function headline(s) {
  const down = s.problems.filter((p) => p.kind === 'down' || p.kind === 'blind');
  return s.problems.length === 1 ? s.problems[0] : down.length === 1 ? down[0] : null;
}

// What you filter stays while you look at other pages.
const search = { show: 'all', text: '' };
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

function build(app) {
  const s = app.state;
  const all = s.things.filter((t) => !t.hidden || t.status === 'down');
  const seen = isLong(s) ? all.filter((t) => fits(s, t)) : all;
  const servers = seen.filter((t) => t.server);
  const sites = seen.filter((t) => !t.server);
  const away = s.things.length - all.length;
  const down = s.problems.filter((p) => p.kind === 'down' || p.kind === 'blind');
  const only = s.things.length === 1;
  let title = 'Everything is working';
  if (app.lost) title = 'Porchlight does not answer';
  else if (headline(s)) title = headline(s).title;
  else if (s.problems.length) title = s.problems.length + ' things need you';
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
    notice(s),
    freshGuests(app),
    links(app),
  ];
  const rest = [
    servers.length > 0 && [
      h('h2', { class: 'section', style: 'margin-top: 0' }, 'Servers'),
      h(
        'div',
        { class: 'list' },
        h(
          'div',
          { class: 'row names' },
          ['Name', 'Status', 'CPU', 'Memory', 'Disk'].map((n) => h('span', {}, n)),
        ),
        servers.map((t) => serverRow(s, t)),
      ),
    ],
    sites.length > 0 && [
      h('h2', { class: 'section', style: servers.length ? '' : 'margin-top: 0' }, 'Websites and services'),
      h(
        'div',
        { class: 'list' },
        h(
          'div',
          { class: 'row site names' },
          ['Name', 'Status', 'Answers in', 'Last 30 days'].map((n) => h('span', {}, n)),
        ),
        sites.map(siteRow),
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
      thing && quietButton(p.thing, thing.quietTill, app.refresh),
    ),
  );
}

function meter(value, limit) {
  if (value === null) return h('span', { class: 'wide soft' }, '–');
  return h(
    'span',
    { class: 'wide' },
    percent(value),
    h(
      'div',
      { class: 'meter' },
      h('i', { class: value > limit && 'high', style: `width: ${Math.max(2, Math.min(100, value))}%` }),
    ),
  );
}

const chip = (t) => {
  const [word, tone] = STATUS[t.status];
  return h('span', { class: 'status ' + tone }, word);
};

function serverRow(s, t) {
  const a = s.settings.alerts;
  const short = [
    ['CPU', t.cpu],
    ['memory', t.memory],
    ['disk', t.disk],
  ]
    .filter(([, v]) => v !== null)
    .map(([n, v]) => n + ' ' + percent(v))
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
    meter(t.cpu, 101),
    meter(t.memory, t.own.memory ?? a.memory),
    meter(t.disk, t.own.disk ?? a.disk),
    chevron(),
  );
}

function siteRow(t) {
  const downs =
    t.downs === 0
      ? Date.now() / 1000 - t.added < 86400
        ? 'Added ' + span(Date.now() / 1000 - t.added) + ' ago'
        : 'Never down'
      : t.downs === 1
        ? 'Down once, ' + span(t.downFor)
        : `Down ${t.downs} times, ${span(t.downFor)} in all`;
  return h(
    'a',
    { class: 'row site', href: '/thing/' + t.id },
    h('span', { class: 'strong' }, t.name),
    chip(t),
    h('span', { hidden: t.status !== 'working' && matchMedia('(max-width: 760px)').matches }, ms(t.ms)),
    h('span', { class: 'wide' + (t.downs ? '' : ' soft') }, downs),
    chevron(),
  );
}
