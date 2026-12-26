import { h, icon, mark, chevron, ask, percent, ms, span, quietButton, STATUS } from './ui.js';

export function overviewPage(app) {
  const el = h('div');
  let last = '';
  const paint = () => {
    const s = app.state;
    // Draw again only when something changed, so nothing jumps under your finger.
    const now = JSON.stringify([s.things, s.problems, s.telegram, app.lost]);
    if (now !== last && !el.querySelector('.popup:not([hidden])')) {
      last = now;
      el.replaceChildren(...build(app));
    }
    const line = el.querySelector('.checked');
    if (line) line.textContent = app.lost || lastChecked(s);
  };
  paint();
  const tick = setInterval(() => {
    const line = el.querySelector('.checked');
    if (line) line.textContent = app.lost || lastChecked(app.state);
  }, 1000);
  return { el, fresh: paint, leave: () => clearInterval(tick) };
}

function lastChecked(s) {
  if (s.checked <= 0) return 'Checking for the first time';
  return 'Last checked ' + span(Math.max(1, s.now - s.checked + (Date.now() - s.got) / 1000)) + ' ago';
}

function build(app) {
  const s = app.state;
  const seen = s.things.filter((t) => !t.hidden || t.status === 'down');
  const servers = seen.filter((t) => t.server);
  const sites = seen.filter((t) => !t.server);
  const away = s.things.length - seen.length;
  const down = s.problems.filter((p) => p.kind === 'down' || p.kind === 'blind');
  const only = s.things.length === 1;
  let title = 'Everything is working';
  if (app.lost) title = 'Porchlight does not answer';
  else if (s.problems.length === 1) title = s.problems[0].title;
  else if (down.length === 1) title = down[0].title;
  else if (s.problems.length) title = s.problems.length + ' things need you';
  else if (s.checked <= 0) title = 'Having a first look';
  return [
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
        s.problems.map((p) => problemCard(app, p, s.problems.length > 1)),
      ),
    notice(s),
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
    away > 0 &&
      h(
        'p',
        { class: 'soft small gap' },
        away + ' hidden. ',
        h('a', { href: '/settings/overview' }, 'Show or move things'),
      ),
  ]
    .flat()
    .filter(Boolean);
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
        h('b', { class: 'strong' }, 'Your last message did not arrive. '),
        h('span', { class: 'soft' }, s.telegram.error),
      ),
      h('a', { class: 'button', href: '/settings/telegram' }, 'Look at Telegram'),
    );
  }
  return null;
}

function problemCard(app, p, named) {
  const thing = app.state.things.find((t) => t.id === p.thing);
  return h(
    'section',
    { class: 'problem' + (p.kind === 'down' || p.kind === 'blind' ? ' is-down' : '') },
    named && h('h2', {}, p.title),
    p.lines.map((line) => h('p', {}, line)),
    p.fix && h('p', { class: 'note' }, h('b', { class: 'strong' }, 'Your note: '), p.fix),
    h(
      'div',
      { class: 'buttons' },
      thing && h('a', { class: 'button', href: '/thing/' + p.thing }, 'See details'),
      h(
        'button',
        {
          class: 'button',
          'aria-pressed': String(p.known),
          title: 'No more reminders about this',
          onclick: async () => {
            await ask('POST', `problems/${p.id}/know`);
            app.refresh();
          },
        },
        p.known ? 'You know about this' : 'I know',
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
      ? 'Never down'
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
