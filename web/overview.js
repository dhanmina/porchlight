import {
  ask,
  chevron,
  clock,
  day,
  h,
  heat,
  icon,
  mark,
  menuButton,
  moment,
  moodOf,
  ms,
  percent,
  span,
  statusOf,
} from './ui.js';
import { containerRows, containersOf } from './containers.js';
import { pauseButton } from './pause.js';
import { lastView } from './nav.js';
import { pinsPart } from './pins.js';
import { isKnown, knownWords, tellAgain } from './known.js';
import { noteHint, noteOpen } from './share.js';
import { tell } from './toast.js';
import { heading, pointed, sorted, titles } from './sort.js';
import {
  backupCanWait,
  backups,
  cameBack,
  codeGone,
  nobodyChecked,
  freshGuests,
  links,
  lookingAround,
  notice,
  oldHealth,
  pauses,
  press,
  unsaved,
} from './notices.js';

export function overviewPage(app) {
  const el = h('div');
  const top = h('div');
  const lists = h('div');
  const bar = h('div');
  const pins = pinsPart(app);
  el.append(top, pins.el, bar, lists);
  let last = '';
  let peek = Boolean(lastView().peek); // show the hidden ones for now
  const again = (closed) => {
    if (closed === true) peek = false; // it would stand under the wrong button
    last = '';
    paint();
  };
  const paint = () => {
    const s = app.state;
    // Draw again only when something changed, so nothing jumps under your finger.
    const now = JSON.stringify([
      s.things,
      s.problems,
      s.ways,
      s.links,
      s.fresh,
      s.unsaved,
      s.oldHealth,
      s.lately,
      s.away,
      s.settings,
      s.settings.holdUntil > s.now, // messages start again
      s.before,
      s.backup,
      app.lost,
    ]);
    if (now !== last && !el.querySelector('.popup:not([hidden])')) {
      last = now;
      const typing = noteOpen.typing();
      const [first, rest] = build(app, again, peek, () => {
        peek = !peek;
        again();
        if (peek) el.querySelector('.hidden-list')?.scrollIntoView({ block: 'end', behavior: 'smooth' });
      });
      top.replaceChildren(...first);
      typing();
      lists.replaceChildren(...rest);
      filterBar(app, bar, again);
    }
    pins.paint();
    subtitle();
  };
  const subtitle = () => {
    const line = el.querySelector('.checked');
    const { text, late = false, small = false } = topLine(app);
    if (line.textContent !== text) line.textContent = text;
    line.classList.toggle('warn', late);
    line.parentElement.classList.toggle('for-phone', small);
    el.classList.toggle('lost', Boolean(app.lost)); // old numbers must not look like now
    for (const age of el.querySelectorAll('[data-start]')) {
      const words = span(nowOf(app.state) - age.dataset.start);
      if (age.textContent !== words) age.textContent = words;
    }
  };
  paint();
  const tick = setInterval(subtitle, 1000);
  for (const name of ['pointermove', 'pointerdown', 'pointerleave']) lists.addEventListener(name, pointed);
  return { el, fresh: paint, view: () => ({ peek }), leave: () => clearInterval(tick) };
}

// One quiet line at the top. What is wrong stands in its own box, so there the line only counts,
// and only a phone shows it, beside the light.
export function topLine(app) {
  const s = app.state;
  // While it updates, it is no surprise that nobody answers.
  if (s.update.busy) return { text: `Updating to ${s.update.busy}. This takes about a minute.` };
  if (app.lost) return { text: `Porchlight does not answer. This is how it was at ${clock(s.checked)}.`, late: true };
  if (s.checked <= 0) return { text: 'Checking everything for the first time. This takes a few seconds.' };
  const old = nowOf(s) - s.checked;
  if (old > s.settings.often + 60) return { text: `Last checked ${span(old)} ago`, late: true };
  const n = s.problems.length;
  const known = s.problems.filter(isKnown);
  if (n > known.length) {
    const also = known.length ? `, you know about ${known.length}` : '';
    return { text: (n === 1 ? '1 problem' : n + ' problems') + also, small: true };
  }
  if (n) return { text: n === 1 ? `${known[0].title}, and you know it.` : `${n} problems, and you know about them.` };
  if (s.settings.paused[''] > s.now) return { text: 'Everything is paused.' };
  // "Everything" is only said when Porchlight knows it about everything.
  const some = (status, one, more) => {
    const list = s.things.filter((t) => t.status === status);
    return list.length === 1 ? one(list[0].name) : list.length && more(list.length);
  };
  const unsure =
    some(
      'trying',
      (name) => `${name} did not answer. Porchlight checks it again.`,
      (n) => `${n} did not answer. Porchlight checks them again.`,
    ) ||
    some(
      'unknown',
      (name) => `Porchlight cannot tell how ${name} is.`,
      (n) => `Porchlight cannot tell how ${n} of them are.`,
    );
  if (unsure) return { text: unsure, late: true };
  const paused = s.things.filter((t) => t.status === 'paused');
  const resting = paused.length === 1 ? paused[0].name + ' is' : paused.length + ' are';
  return { text: 'Everything is working, checked just now.' + (paused.length ? ` ${resting} paused.` : '') };
}
const nowOf = (s) => s.now + (Date.now() - s.got) / 1000;

// What you filter stays while you look at other pages.
const search = { show: 'all', text: '' };

const OPEN = { id: 0 }; // the problem that is open, when there are more
const FEW = 6;
const isLong = (s) => s.things.length - containersOf(s).length > FEW;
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
            changed(true);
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
  const count = s.problems.length; // the same number as at the top
  for (const chip of bar.querySelectorAll('.chip')) {
    chip.setAttribute('aria-pressed', String(chip.dataset.show === search.show));
    if (chip.dataset.show === 'trouble') chip.textContent = 'Problems' + (count ? ` (${count})` : '');
  }
}

// An empty list says what is true about what you chose.
function emptyWords(app, again) {
  const s = app.state;
  const all = () => {
    search.show = 'all';
    search.text = '';
    /** @type {HTMLInputElement} */
    const field = document.querySelector('.search input');
    if (field) field.value = '';
    again();
  };
  const add = h('a', { href: '/add' }, 'Add one');
  const words = search.text
    ? [`Nothing is called "${search.text}". `, h('button', { class: 'link', type: 'button', onclick: all }, 'Show all')]
    : search.show === 'servers'
      ? ['No servers yet. ', add]
      : search.show === 'apps'
        ? ['No websites or services yet. ', add]
        : s.problems.length
          ? ['See the box at the top.']
          : [h('b', { class: 'strong' }, 'No problems. '), topLine(app).text];
  return h('p', { class: 'card soft' }, words);
}

function build(app, again, peek, togglePeek) {
  const s = app.state;
  const isAway = (t) => t.hidden && t.status !== 'down';
  const things = s.things.filter((t) => t.kind !== 'container');
  const all = things.filter(
    (t) => !isAway(t) || (isLong(s) && (search.text || (search.show === 'trouble' && inTrouble(s, t)))),
  );
  // A problem is never hidden, and neither is what somebody searches.
  const hidden = things.filter(isAway);
  const looks = search.text || search.show === 'trouble';
  const away = looks ? [] : hidden.filter((t) => fits(s, t));
  // All containers are one line, and it stays when you look for apps.
  const boxes = search.text || !['all', 'apps'].includes(search.show) ? [] : containerRows(s, (t) => siteRow(s, t));
  const seen = isLong(s) ? all.filter((t) => fits(s, t)) : all;
  const servers = sorted(
    'servers',
    seen.filter((t) => t.server),
  );
  const sites = sorted(
    'sites',
    seen.filter((t) => !t.server),
  );
  // What you know has a row that says it. Without a row it must not be forgotten.
  const fresh = s.problems.filter((p) => !isKnown(p));
  const known = s.problems.filter(isKnown);
  const rowed = (p) => p.kind === 'down' && [...servers, ...sites].some((t) => t.id === p.thing);
  const quiet = known.filter((p) => !rowed(p));
  const only = s.things.length === 1 && !s.settings.docker.first;
  const first = [
    h('div', { class: 'calm' }, mark(24, moodOf(app)), h('h1', { class: 'checked' })),
    (fresh.length > 0 || quiet.length > 0 || noteHint(app)) &&
      h(
        'div',
        { class: 'trouble' },
        fresh.map((p) => (isOpenCard(s, p) ? problemCard(app, p) : problemLine(app, p, again))),
        quiet.length > 0 && knownPart(app, quiet, fresh.length + known.length > quiet.length, again),
        noteHint(app),
      ),
    nobodyChecked(app),
    cameBack(app),
    lookingAround(app),
    pauses(app),
    !backupCanWait(app) && backups(app),
    oldHealth(app),
    hints(app, again),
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
    (sites.length > 0 || boxes.length > 0) && [
      heading('sites', 'Websites and services', sites.length, !servers.length, again),
      h(
        'div',
        { class: 'list sites' },
        titles('sites', again),
        sites.map((t) => siteRow(s, t)),
        boxes,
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
    !servers.length && !sites.length && !boxes.length && emptyWords(app, again),
    s.settings.overview.lately && s.lately.length > 0 && !search.text && search.show === 'all' && lately(s),
    away.length > 0 &&
      h(
        'button',
        { class: 'link quiet', type: 'button', 'data-key': 'peek', onclick: togglePeek },
        peek
          ? 'Close'
          : away.length === 1
            ? `${away[0].name} is not on your Overview. Show it`
            : `${away.length} ${{ servers: 'servers', apps: 'apps' }[search.show] ?? 'things'} are not on your Overview. Show them`,
      ),
    // They get their own list, so nothing above moves.
    away.length > 0 &&
      peek && [
        h('h2', { class: 'section' }, 'Not on your Overview'),
        h('div', { class: 'list hidden-list' }, away.map(hiddenRow)),
      ],
  ];
  return [first.flat().filter(Boolean), rest.flat().filter(Boolean)];
}

// These can wait, so only the first one is open. The others would push your servers away.
let allHints = false;
function hints(app, again) {
  const list = [
    notice(app),
    freshGuests(app),
    codeGone(app),
    backupCanWait(app) && backups(app),
    unsaved(app),
    links(app),
  ].filter(Boolean);
  if (list.length < 2) return list;
  const toggle = () => {
    allHints = !allHints;
    again();
  };
  const words = allHints ? 'Show less' : `Show ${list.length - 1} more`;
  return [
    ...(allHints ? list : list.slice(0, 1)),
    h(
      'button',
      {
        class: 'link quiet more-hints',
        type: 'button',
        'data-key': 'hints',
        'aria-expanded': String(allHints),
        onclick: toggle,
      },
      words,
    ),
  ];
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

// "Since 2:18 PM." becomes "For 2 minutes, since 2:18 PM.", with the reason behind it.
function problemLines(app, p) {
  const [since, ...rest] = p.lines;
  if (!since?.startsWith('Since ')) return p.lines.map((line) => h('p', {}, line));
  const why = p.why && rest[0] === p.why ? ' ' + rest.shift() : '';
  const age = h('span', { 'data-start': p.start }, span(nowOf(app.state) - p.start));
  const other = day(p.start) !== day(app.state.now);
  return [
    h('p', {}, 'For ', age, ', since ' + (other ? moment(p.start) + '.' : since.slice(6)) + why),
    rest.map((line) => h('p', {}, line)),
  ];
}

const REMIND = [
  ['hour', 'In 1 hour'],
  ['day', 'Tomorrow'],
  ['week', 'In a week'],
];

// Many problems would push everything else off the screen, so only one is open.
function isOpenCard(s, p) {
  const waiting = s.problems.filter((x) => !isKnown(x));
  if (waiting.length < 2 || !waiting.includes(p)) return true;
  return p === (waiting.find((x) => x.id === OPEN.id) ?? waiting[0]);
}

let allKnown = false;
function knownPart(app, list, more, again) {
  const n = list.length;
  const flip = () => {
    allKnown = !allKnown;
    again();
  };
  const what = more ? `${n} more` : `${n} problem${n === 1 ? '' : 's'}`;
  return h(
    'div',
    { class: 'known-part' },
    h(
      'p',
      { class: 'soft' },
      `You know about ${what}. `,
      h(
        'button',
        { class: 'link', type: 'button', 'data-key': 'known', 'aria-expanded': String(allKnown), onclick: flip },
        allKnown ? 'Close' : n === 1 ? 'Show it' : 'Show them',
      ),
    ),
    allKnown && list.map((p) => knownCard(app, p)),
  );
}

function knownCard(app, p) {
  const thing = app.state.things.some((t) => t.id === p.thing);
  return h(
    'div',
    { class: 'problem is-known' },
    h('span', {}, h('b', { class: 'strong' }, p.title + '. '), h('span', { class: 'soft' }, knownWords(p))),
    h(
      'span',
      { class: 'buttons' },
      thing && h('a', { class: 'button', href: '/thing/' + p.thing }, 'See details'),
      h('button', { class: 'button plain', type: 'button', onclick: tellAgain(app, p) }, 'Tell me again'),
    ),
  );
}

function problemLine(app, p, again) {
  const open = () => {
    OPEN.id = p.id;
    again();
  };
  return h(
    'button',
    {
      class: 'problem is-line' + (p.kind === 'down' || p.kind === 'blind' ? ' is-down' : ''),
      type: 'button',
      'aria-expanded': 'false',
      'data-key': 'problem-' + p.id,
      onclick: open,
    },
    h('b', { class: 'strong' }, p.title),
    h('span', { class: 'soft' }, 'For ', h('span', { 'data-start': p.start }, span(nowOf(app.state) - p.start))),
    icon('next', 18),
  );
}

function problemCard(app, p) {
  const thing = app.state.things.find((t) => t.id === p.thing);
  const about = p.name;
  const undo = async () => {
    await ask('POST', `problems/${p.id}/undo`);
    await app.refresh();
    return `Messages about ${about} come again`;
  };
  const said = {
    know: () => ({ title: `No more messages about ${about}`, text: 'Until something new happens', undo }),
    out: () => ({
      title: p.kind === 'lost' ? `${p.members.join(', ')}: removed from Porchlight` : `${about}: off the list`,
      text: p.kind === 'lost' ? '' : 'It comes back when you plug it in',
    }),
  };
  const choose = (what) => async (e) => {
    const next = () => app.state.problems.find((x) => x.id === p.id)?.next;
    await press(app, () => ask('POST', `problems/${p.id}/${what}`))(e);
    if (app.lost) return;
    const card = said[what]?.() ?? { title: `${about}: I remind you ${next() ?? 'later'}`, undo };
    tell({ key: 'problem ' + p.id, ...card });
  };
  const can = (what) => p.choices.includes(what);
  return h(
    'section',
    { class: 'problem' + (p.kind === 'down' || p.kind === 'blind' ? ' is-down' : '') },
    h('h2', {}, p.title),
    problemLines(app, p),
    p.fix && h('p', { class: 'note' }, h('b', { class: 'strong' }, 'Your note: '), p.fix),
    h(
      'div',
      { class: 'buttons' },
      thing && h('a', { class: 'button', href: '/thing/' + p.thing }, 'See details'),
      h('button', { class: 'button', title: 'Stop the reminders about this', onclick: choose('know') }, 'I know'),
      can('out') &&
        h(
          'button',
          { class: 'button', title: 'Take it off the list', onclick: choose('out') },
          p.kind === 'lost'
            ? p.members.length > 1
              ? 'I removed them'
              : 'I removed it'
            : p.drives.length > 1
              ? 'I took them out'
              : 'I took it out',
        ),
      // Without a way to send it, a reminder would never come.
      Object.values(app.state.ways).some((w) => w.connected) &&
        REMIND.some(([what]) => can(what)) &&
        menuButton(
          'Remind me',
          REMIND.filter(([what]) => can(what)).map(([what, words]) => [words, choose(what)]),
        ),
      thing?.turnedOff &&
        h(
          'button',
          {
            class: 'button',
            title: 'Never tell me when this is off',
            onclick: press(app, () => ask('PATCH', 'things/' + p.thing, { okayOff: true }), {
              title: `${thing.name} is okay to be off`,
              text: 'You get no messages when it is off',
              undo: async () => {
                await ask('PATCH', 'things/' + p.thing, { okayOff: false });
                await app.refresh();
                return `You get messages when ${thing.name} is off`;
              },
            }),
          },
          'It is okay to be off',
        ),
      thing && pauseButton(p.thing, 0, app.refresh, thing.name),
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

// It went down together with its server, so it is no problem of its own.
function downWith(s, t) {
  if (t.status !== 'down' || s.problems.some((p) => p.thing === t.id)) return '';
  let up = s.things.find((x) => x.id === t.runsOn);
  while (up && !s.problems.some((p) => p.thing === up.id)) up = s.things.find((x) => x.id === up.runsOn);
  return up ? 'Down with ' + up.name : '';
}

const chip = (t, s) => {
  const together = s && downWith(s, t);
  if (together) return h('span', { class: 'status bad' }, together);
  const [word, tone] = statusOf(t);
  const known = s?.problems.some((p) => p.thing === t.id && p.kind === 'down' && isKnown(p));
  return h('span', { class: 'status ' + tone }, word + (known ? ', you know' : ''));
};

function serverRow(s, t) {
  const a = s.settings.alerts;
  const show = s.settings.overview.heat;
  // Too hot always shows, also when the owner does not want to see temperatures here.
  const cpuHeat = show || t.hot ? t.heat : null;
  // Another drive than the main one shows only when it needs you, so it says its name.
  const { name, full, hot } = t.shown;
  const note = name && `${hot ? 'Too hot' : full === 'yes' ? 'Too full' : 'Almost full'}: ${name}`;
  const driveHeat = show || hot ? t.shown.heat : null;
  const short = [
    ['CPU', t.cpu, cpuHeat, t.hot],
    ['memory', t.memory],
    [name ? 'disk ' + name : 'disk', t.shown.disk, driveHeat, hot],
  ]
    .filter(([, v]) => v !== null)
    .flatMap(([n, v, degrees, tooHot], i) => [
      (i ? ', ' : '') + n + ' ' + percent(v),
      degrees ? h('span', { class: tooHot && 'bad strong' }, ' ' + heat(degrees)) : '',
    ]);
  return h(
    'a',
    { class: 'row', href: '/thing/' + t.id },
    h(
      'span',
      {},
      h('span', { class: 'strong' }, t.name),
      t.about && h('div', { class: 'small soft about' }, t.about),
      h('span', { class: 'short' }, short.length ? short : t.status === 'off' ? t.about : t.why || t.about),
    ),
    chip(t, s),
    meter(t.cpu, false, cpuHeat, t.hot),
    meter(t.memory, t.memory > (t.own.memory ?? a.memory)),
    meter(t.shown.disk, full === 'yes', driveHeat, hot, note),
    chevron(),
  );
}

const hiddenRow = (t) =>
  h('a', { class: 'row', href: '/thing/' + t.id }, h('span', { class: 'strong' }, t.name), chip(t), chevron());

// "None in 5 days", or how often it was down. It looks back 30 days, or less when it is new here.
function problemWords(s, t) {
  if (t.downs === 1) return 'Down once, ' + span(t.downFor);
  if (t.downs) return `Down ${t.downs} times, ${span(t.downFor)} in total`;
  if (t.offs === 1) return 'Off once, ' + span(t.offFor);
  if (t.offs) return `Off ${t.offs} times, ${span(t.offFor)} in total`;
  const days = Math.min(30, Math.floor((s.now - Math.max(t.added, t.cleared || 0)) / 86400));
  return days < 1 ? 'None so far' : `None in ${days} day${days === 1 ? '' : 's'}`;
}

function siteRow(s, t) {
  return h(
    'a',
    { class: 'row site', href: '/thing/' + t.id },
    h('span', { class: 'strong' }, t.name),
    chip(t, s),
    h('span', { hidden: t.status !== 'working' && matchMedia('(max-width: 760px)').matches }, ms(t.ms)),
    h('span', { class: 'wide' + (t.downs ? '' : ' soft') }, problemWords(s, t)),
    chevron(),
  );
}
