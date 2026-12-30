import {
  h,
  s as svg,
  icon,
  chevron,
  ask,
  bytes,
  hourName,
  sure,
  toHeat,
  fromHeat,
  heatUnit,
  isPhone,
  passwordBox,
} from './ui.js';
import { pauseButton } from './pause.js';
import { backLink, cameFrom } from './nav.js';
import { sortable } from './drag.js';
import { roomForCards, saver, choice, select, toggle, number, oneAtATime, AFTER, wordFor, sameWidth } from './rows.js';
import { PERCENTS, degrees, overAll } from './limits.js';
import { loudList, loudWords } from './loud.js';
import { WAYS, broken, connected, messagesPart } from './messages.js';
import { lookAgain, moveSteps, updateMood, updatesPart } from './updates.js';
import { draw } from './chart.js';
import { colorHint, paintOf, picker } from './colors.js';
import { stylePicker } from './compare.js';
import { dayAndTime, restoreForm, saveForm, undoRestore } from './backup.js';
import { autoRow, dayName } from './autobackup.js';
import { strengthLine } from './strength.js';
import { secondRow } from './second.js';
import { devicesRow } from './devices.js';
import { sharePart } from './share.js';
import { tell } from './toast.js';

// The menu in three groups. The addresses are the old ones.
const GROUPS = { messages: 'Messages', overview: 'Pages', proxmox: 'Porchlight', checks: 'Porchlight' };
const SECTIONS = [
  ['messages', 'Send to', 'plane', 'How Porchlight tells you when something is wrong. You can use more than one.'],
  ['alerts', 'Alerts', 'bell', 'These are for everything. To change them for one server, open it and press its gear.'],
  ['quiet', 'Quiet hours', 'moon', 'Sleep, unless it is something important.'],
  ['overview', 'Overview', 'list', 'Drag to change the order. Turn off what you do not want to see.'],
  ['look', 'Look', 'look', 'The same on all your devices.'],
  ['share', 'Porch window', 'share', 'Others see if things work, without your password.'],
  ['proxmox', 'Proxmox', 'boxes', 'Where the numbers of your containers and VMs come from.'],
  ['checks', 'Checks and history', 'clock', 'How often it looks, and how much it remembers.'],
  ['safety', 'Password and backup', 'lock', 'Your password, and one file to get everything back.'],
  ['updates', 'Updates', 'fresh', 'New versions of Porchlight.'],
];
// The Overview can open "Save a backup".
let saveNow = false;
export const openSave = () => (saveNow = true);

// The change to the small history needs space for both of them.
const TIGHT = '. It can be much smaller, but your disk has no space for the change. It tries again at the next start.';
const EVERYTHING = 'Everything in one file: settings, history and connections';
const hasHeat = (s) => s.things.some((t) => t.heat != null || t.drives?.some((d) => d.heat != null));

// Nobody sees a page for something they do not have.
const sectionsOf = (s) =>
  SECTIONS.filter(([x]) => (x !== 'proxmox' || s.proxmox) && (x !== 'quiet' || connected(s).length));
function wayHint(s) {
  const on = connected(s);
  if (broken(s).length) return 'Not working';
  return on.length > 1 ? on.length + ' ways' : on.length ? WAYS[on[0]][0] : 'Not connected';
}
const NORMAL = {
  after: 60,
  disk: 85,
  memory: 90,
  heat: 80,
  health: true,
  heatNvme: 70,
  heatHdd: 55,
  cpuFor: 0,
  slow: true,
  cert: true,
  domain: true,
  backup: 8,
  remind: 60,
  back: '',
};
const CPU = [
  [0, 'Never tell me'],
  [10, 'For 10 minutes'],
  [60, 'For 1 hour'],
];
const BACKUP = [
  [0, 'Never tell me'],
  [2, '2 days'],
  [8, '8 days'],
  [32, '32 days'],
];
const BACK = [
  ['', 'A message without a sound'],
  ['sound', 'A message with a sound'],
  ['change', 'No new message'],
];
const REMIND = [
  [0, 'Never'],
  [60, 'After 1 hour'],
  [180, 'Every 3 hours'],
  [1440, 'Every day'],
];

// Shows one thing on the Overview, or takes it away.
export async function hide(app, t, hidden) {
  const words = (h) => `${t.name} is ${h ? 'not ' : ''}on your Overview`;
  await ask('PATCH', 'things/' + t.id, { hidden });
  await app.refresh();
  tell({
    key: 'hide ' + t.id,
    title: words(hidden),
    was: !hidden,
    now: hidden,
    undo: async (first) => {
      await ask('PATCH', 'things/' + t.id, { hidden: first });
      await app.refresh();
      app.redraw();
      return words(first);
    },
  });
}

export function settingsPage(app, id) {
  const el = h('div');
  const page = { el, name: 'Settings' };
  const card = h('div', { class: 'card' });
  let open = '';
  const show = () => {
    const sections = sectionsOf(app.state);
    if (id === 'telegram') id = 'messages'; // its old address
    const now = sections.find(([x]) => x === id);
    const [key, name, , text] = now || sections[0];
    const set = app.state.settings;
    const save = saver(
      app,
      async (change) => {
        await ask('PATCH', 'settings', change);
        await app.refresh();
      },
      () => app.state.settings,
    );
    const again = () => {
      fill();
    };
    const hints = {
      alerts: 'After ' + wordFor(AFTER, set.alerts.after),
      quiet: set.quiet.on ? hourName(set.quiet.from) + ' to ' + hourName(set.quiet.until) : 'Off',
      messages: wayHint(app.state),
      share: set.share ? (set.share.on ? 'On' : 'Off') : '',
      updates: app.state.update.ready ? app.state.update.version : '',
      proxmox: app.state.proxmox ? 'Connected' : 'Not connected',
    };
    const fill = () => {
      card.replaceChildren(
        h('div', { class: 'card-top' }, h('h2', { 'aria-level': isPhone() ? 1 : 2 }, name)),
        h(
          'p',
          {},
          text,
          key === 'look' && connected(app.state).length > 0 && ' Your messages use the clock and temperature too.',
        ),
        h('div', {}, PARTS[key](app, save, again)),
      );
      sameWidth(card);
      requestAnimationFrame(() => roomForCards(card));
    };
    fill();
    open = key;
    if (key === 'updates' && now) lookAgain(app, () => open === key && fill());
    // Now the owner knows how the update went.
    if (key === 'updates' && ['updated', 'failed'].includes(app.state.update.notice)) {
      ask('POST', 'update/seen').then(app.refresh, () => {});
    }
    page.title = name;
    el.replaceChildren(
      now && (isPhone() || cameFrom()) ? backLink('/settings', 'Settings') : '',
      h('h1', { class: 'head' + (now ? ' away' : '') }, 'Settings'),
      h(
        'div',
        { class: 'sides' + (now ? ' open' : '') },
        h(
          'nav',
          { class: 'menu', 'aria-label': 'Settings' },
          sections.map(([x, title, shape], n) => [
            (GROUPS[x] && GROUPS[x] !== GROUPS[sections[n - 1]?.[0]] && h('h2', { class: 'menu-head' }, GROUPS[x])) ||
              null,
            h(
              'a',
              {
                class: 'pick',
                href: '/settings/' + x,
                'data-instead': !isPhone(),
                'aria-current': x === key && !(isPhone() && !now) && 'page',
              },
              icon(shape),
              h('span', {}, title),
              x === 'updates' && h('i', { class: 'news-dot', 'aria-hidden': 'true' }),
              h('span', { class: 'hint' }, hints[x] || ''),
              chevron(),
            ),
          ]),
        ),
        card,
      ),
    );
  };
  show();
  // An update can start and end while you look at it.
  let mood = updateMood(app);
  page.fresh = () => {
    if (id !== 'updates' || updateMood(app) === mood) return;
    mood = updateMood(app);
    if (!moveSteps(app)) show();
  };
  page.back = () => id === 'updates' && lookAgain(app);
  page.moved = (path) => {
    if (!path.startsWith('/settings')) return false;
    id = path.split('/')[2];
    show();
    card.scrollTop = 0;
    return true;
  };
  return page;
}

// How the graphs look, with a small one that changes while you choose.
const SOME = [38, 39, 38, 40, 39, 41, 40, 38, 39, 24, 18, 17, 18, 17, 19, 18, 17, 18];
const STYLE = { line: 'Line', soft: 'Soft fill', solid: 'Solid' };
function graphLook(l, save) {
  let { style, color } = l;
  let timer;
  const chart = svg('svg', { class: 'chart', height: 90 });
  const hint = h('p', { class: 'small soft', role: 'status' });
  const show = () => {
    const lines = [{ values: SOME, color: paintOf(color), fill: style }];
    draw(chart, { lines, what: 'memory', end: 0, step: 60, height: 90, plain: true, fit: true });
    hint.textContent = colorHint(color);
  };
  requestAnimationFrame(show);
  return h(
    'div',
    { class: 'graph-look' },
    h('h3', { 'aria-level': isPhone() ? 2 : 3 }, 'Graphs'),
    chart,
    choice({
      name: 'Style',
      field: stylePicker(style, (v) => {
        style = v;
        show();
        save({ look: { style } }, null, {
          title: 'Style of the graphs: ' + STYLE[style],
          back: 'The style is like before',
        });
      }),
    }),
    h(
      'div',
      { class: 'choice' },
      h('span', { class: 'words strong' }, 'Color'),
      picker('the graphs', color, (v) => {
        color = v;
        show();
        clearTimeout(timer);
        timer = setTimeout(
          () =>
            save({ look: { color } }, null, { title: 'The graphs have a new color', back: 'The color is like before' }),
          400,
        );
      }),
    ),
    hint,
  );
}

// What was here before the last restore, for a week.
function undoRow(app) {
  const { before } = app.state;
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const press = () => {
    wrong.textContent = '';
    undoRestore(before).catch((e) => {
      wrong.textContent = e.message;
    });
  };
  const until = new Date(before.until * 1000).toLocaleDateString([], { month: 'long', day: 'numeric' });
  const [name, help, word] = before.undone
    ? ['Use the backup again', `You undid the restore on ${dayAndTime(before.at)}. Possible until ${until}`, 'Use it']
    : ['Undo the restore', `Like it was on ${dayAndTime(before.at)}. Possible until ${until}`, 'Undo'];
  return [choice({ name, help, field: h('button', { class: 'button', type: 'button', onclick: press }, word) }), wrong];
}

const PARTS = {
  alerts(app, save, again) {
    const a = { back: '', ...app.state.settings.alerts };
    const one = (key, name, help, show, field, over = '') =>
      choice({
        name,
        help,
        field,
        over,
        normal: a[key] !== NORMAL[key] && show(NORMAL[key]),
      });
    const change = (key) => async (v, field) => {
      return (await save({ alerts: { [key]: v } }, field)) && again();
    };
    const list = (key, name, options, help) =>
      one(key, name, help, (v) => wordFor(options, v), select(name, options, a[key], change(key)));
    const amount = (key, name, help) =>
      one(
        key,
        name,
        help,
        (v) => v + '%',
        number(name, a[key], '%', change(key), PERCENTS),
        overAll(app.state, key, a[key]),
      );
    const warmth = (key, name, help) =>
      one(
        key,
        name,
        help,
        (v) => Math.round(toHeat(v)) + ' ' + heatUnit(),
        number(
          name,
          Math.round(toHeat(a[key])),
          heatUnit(),
          (v, f) => change(key)(Math.round(fromHeat(v)), f),
          degrees(),
        ),
        overAll(app.state, key, a[key]),
      );
    const things = app.state.things;
    const servers = things.some((t) => t.server);
    const drives = things.flatMap((t) => t.drives || []).filter((d) => d.heat != null);
    const hot = hasHeat(app.state);
    const sites = things.some((t) => t.kind === 'website');
    const paused = app.state.settings.paused[''] || 0;
    const canSend = connected(app.state).length > 0;
    const group = (title, ...rows) => {
      const seen = rows.filter(Boolean);
      return seen.length > 0 && h('div', { class: 'group' }, h('h3', { 'aria-level': isPhone() ? 2 : 3 }, title), seen);
    };
    return [
      (canSend || paused > app.state.now) &&
        choice({
          name: 'Pause everything',
          help: 'No messages at all, while you work on something big',
          field: pauseButton(
            '',
            paused,
            async () => {
              await app.refresh();
              again();
            },
            'Everything',
          ),
        }),
      group(
        'When something is down',
        list('after', 'Tell me after it is down for', AFTER),
        list('remind', 'Remind me if it is still down', REMIND),
        canSend && list('back', 'When it works again', BACK),
      ),
      group(
        'Servers',
        servers && amount('disk', 'Disk is above'),
        servers && amount('memory', 'Memory is above', 'For longer than 10 minutes'),
        servers && list('cpuFor', 'CPU stays above 90%', CPU),
        hot && warmth('heat', 'CPU is hotter than'),
      ),
      group(
        'Drives',
        things.some((t) => (t.drives || []).some((d) => d.kind !== 'storage')) &&
          one(
            'health',
            'A drive gets worse',
            'When it shows signs that it may fail',
            () => 'on',
            toggle('A drive gets worse', a.health, change('health')),
          ),
        drives.some((d) => d.kind !== 'hdd') && warmth('heatNvme', 'An SSD is hotter than', 'NVMe and SATA'),
        drives.some((d) => d.kind === 'hdd') && warmth('heatHdd', 'A hard drive is hotter than'),
      ),
      group(
        'Websites',
        sites &&
          one(
            'slow',
            'A website is slower than usual',
            'Three times slower than in the last week',
            () => 'on',
            toggle('A website is slower than usual', a.slow, change('slow')),
          ),
        sites &&
          one(
            'cert',
            'A certificate stops working soon',
            'Two weeks before',
            () => 'on',
            toggle('A certificate stops working soon', a.cert, change('cert')),
          ),
        sites &&
          one(
            'domain',
            'A domain ends soon',
            '21 days before, then 7, then 1',
            () => 'on',
            toggle('A domain ends soon', a.domain, change('domain')),
          ),
      ),
      group(
        'Backups',
        app.state.proxmox && list('backup', 'A backup is older than', BACKUP, 'Only for your backup jobs in Proxmox'),
      ),
    ];
  },

  quiet(app, save, again) {
    const q = app.state.settings.quiet;
    const change = (part) => async (v, f) => {
      return (await save({ quiet: { [part]: v } }, f)) && again();
    };
    const hours = Array.from({ length: 24 }, (_, i) => [i, hourName(i)]);
    // Both are in one row, so each one has its own name on the card.
    const named = (name, field) => {
      field.dataset.name = name;
      return field;
    };
    const page = oneAtATime('Quiet hours');
    const button = h('button', { class: 'button', type: 'button' }, 'Choose');
    button.addEventListener('click', () =>
      page.open(
        'These still make a sound',
        'In your quiet hours, all the others come without a sound.',
        () => loudList(app, save),
        button,
      ),
    );
    page.list.append(
      ...[
        choice({
          name: 'Use quiet hours',
          help: 'Messages still come, but without a sound',
          field: toggle('Use quiet hours', q.on, change('on')),
        }),
        q.on &&
          choice({
            name: 'Time',
            field: h(
              'span',
              { class: 'from-until' },
              named('Quiet hours from', select('From', hours, q.from, change('from'))),
              h('span', { class: 'soft' }, 'until'),
              named('Quiet hours until', select('Until', hours, q.until, change('until'))),
            ),
          }),
        q.on && choice({ name: 'These still make a sound', help: loudWords(app), field: button }),
      ].filter(Boolean),
    );
    return page.el;
  },

  overview(app, save) {
    const part = (key, name, help) =>
      choice({
        name,
        help,
        field: toggle(name, app.state.settings.overview[key], (v, f) => save({ overview: { [key]: v } }, f)),
      });
    const group = (title, things) => {
      if (!things.length) return null;
      const list = h(
        'div',
        {},
        things.map((t) => {
          const row = h(
            'div',
            { class: 'mover' + (t.hidden ? ' away' : ''), 'data-id': t.id },
            h(
              'button',
              { class: 'grip', type: 'button', 'aria-label': `Move ${t.name}. Drag it, or use the arrow keys.` },
              icon('grip', 22),
            ),
            h('span', {}, t.name),
            toggle('Show ' + t.name, !t.hidden, async (v) => {
              await hide(app, t, !v);
              row.classList.toggle('away', !v);
            }),
          );
          return row;
        }),
      );
      sortable(list, async () => {
        const ids = [...list.children].map((row) => row.dataset.id);
        const before = app.state.things.map((t) => t.id);
        const others = before.filter((x) => !ids.includes(x));
        await ask('POST', 'order', [...ids, ...others]);
        await app.refresh();
        tell({
          key: 'order',
          title: 'New order on the Overview',
          was: before,
          now: app.state.things.map((t) => t.id),
          undo: async (first) => {
            await ask('POST', 'order', first);
            await app.refresh();
            app.redraw();
            return 'The order is like before';
          },
        });
      });
      return [h('p', { class: 'soft small', style: 'margin: 18px 0 4px' }, title), list];
    };
    return [
      h('p', { class: 'soft small', style: 'margin: 12px 0 4px' }, 'Also show'),
      h(
        'div',
        {},
        hasHeat(app.state) && part('heat', 'Temperature', 'Beside CPU and Disk, for servers that have it'),
        part('lately', 'Lately', 'The last five things that happened'),
      ),
      group(
        'Servers',
        app.state.things.filter((t) => t.server),
      ),
      group(
        'Websites and services',
        app.state.things.filter((t) => !t.server && t.kind !== 'container'),
      ),
    ];
  },

  messages: messagesPart,

  share: sharePart,

  updates: updatesPart,

  proxmox(app, save, again) {
    if (!app.state.proxmox)
      return choice({
        name: 'Not connected',
        help: 'You need this only if you use Proxmox',
        field: h('a', { class: 'button', href: '/add/proxmox' }, 'Connect'),
      });
    const link = app.state.settings.proxmox;
    return [
      choice({
        name: link.address.replace('https://', ''),
        help: link.user,
        field: h('a', { class: 'button', href: '/add/proxmox' }, 'Add servers'),
      }),
      choice({
        name: 'Disconnect',
        help: 'Its containers and VMs leave Porchlight',
        field: h(
          'button',
          {
            class: 'button',
            onclick: async () => {
              if (
                !(await sure(
                  'Disconnect Proxmox?',
                  'All its containers and VMs leave Porchlight, with their history. Nothing changes in Proxmox.',
                  'Disconnect',
                ))
              )
                return;
              await ask('DELETE', 'proxmox');
              await app.refresh();
              again();
              tell({ title: 'Proxmox is disconnected' });
            },
          },
          'Disconnect',
        ),
      }),
    ];
  },

  look(app, save, again) {
    const s = app.state.settings;
    const l = s.look;
    const zones = Intl.supportedValuesOf?.('timeZone') || [s.zone];
    const row = (key, name, options) =>
      choice({
        name,
        field: select(name, options, l[key], async (v, f) => {
          return (await save({ look: { [key]: v } }, f)) && again();
        }),
      });
    return [
      row('theme', 'Light or dark', [
        ['auto', 'Same as my device'],
        ['light', 'Light'],
        ['dark', 'Dark'],
      ]),
      row('clock', 'Clock', [
        ['auto', 'Same as my device'],
        ['12', '12 hour'],
        ['24', '24 hour'],
      ]),
      choice({
        name: 'Time zone',
        help: connected(app.state).length ? 'For quiet hours and messages' : 'For the times in messages',
        field: select(
          'Time zone',
          zones.map((z) => [z, z.replaceAll('_', ' ')]),
          s.zone,
          (v, f) => save({ zone: v }, f),
        ),
      }),
      hasHeat(app.state) &&
        row('heat', 'Temperature', [
          ['c', 'Celsius'],
          ['f', 'Fahrenheit'],
        ]),
      graphLook(l, save),
    ];
  },

  checks(app, save) {
    const s = app.state.settings;
    return [
      choice({
        name: 'Check everything every',
        help: 'Slower is easier on a small server',
        field: select(
          'Check everything every',
          [
            [20, '20 seconds'],
            [30, '30 seconds'],
            [60, '1 minute'],
            [300, '5 minutes'],
          ],
          s.often,
          (v, f) => save({ often: v }, f),
        ),
      }),
      choice({
        name: 'Keep history for',
        help: `Using ${bytes(app.state.size)} now` + (app.state.oldForm ? TIGHT : ''),
        field: select(
          'Keep history for',
          [
            [30, '1 month'],
            [180, '6 months'],
            [365, '1 year'],
            [0, 'Forever'],
          ],
          s.keep,
          (v, f) => save({ keep: v }, f),
        ),
      }),
    ];
  },

  safety(app) {
    const page = oneAtATime('Password and backup');
    const row = (name, help, word, open) => {
      const press = (e) => open(e.currentTarget);
      return choice({ name, help, field: h('button', { class: 'button', type: 'button', onclick: press }, word) });
    };
    // next goes on with what needed another password.
    const passwordForm = (next) => {
      const { input: old, box: oldBox } = passwordBox({ autocomplete: 'current-password' });
      const { input: fresh, box: freshBox } = passwordBox({ autocomplete: 'new-password' });
      const bad = h('p', { class: 'wrong-text', role: 'alert' });
      const button = h('button', { class: 'button main' }, 'Change password');
      const send = async (e) => {
        e.preventDefault();
        button.disabled = true;
        bad.textContent = '';
        try {
          await ask('POST', 'password', { old: old.value, new: fresh.value });
          await app.refresh();
          if (next) next(fresh.value);
          else page.back({ title: 'Your password is changed', text: 'Other devices have to sign in again' });
        } catch (err) {
          bad.textContent = err.message;
        }
        button.disabled = false;
      };
      return h(
        'form',
        { class: 'form', onsubmit: send },
        h('label', {}, h('span', {}, 'Old password'), oldBox),
        h('label', {}, h('span', {}, 'New password'), freshBox, strengthLine(fresh)),
        bad,
        h('div', {}, button),
      );
    };
    const change = (next, button) =>
      page.open('Change your password', 'Other devices have to sign in again.', () => passwordForm(next), button);
    const saved = () =>
      page.back({ title: 'Your backup is in your downloads', text: 'Keep it somewhere else than on this server' });
    const save = (typed, button) =>
      page.open('Save a backup', EVERYTHING, () => saveForm(saved, () => change(save), typed), button);
    if (saveNow) {
      saveNow = false;
      requestAnimationFrame(() => save());
    }
    const { savedAt } = app.state.settings;
    page.list.append(
      ...[
        row('Password', 'To sign in to Porchlight', 'Change', (b) => change(null, b)),
        secondRow(app, page),
        devicesRow(page),
        row('Backup', savedAt ? 'Last saved ' + dayName(savedAt) : EVERYTHING, 'Save a backup', (b) => save('', b)),
        autoRow(app, page, change),
        row('Get everything back', 'From a backup that you saved, also from another server', 'Open a backup', (b) =>
          page.open(
            'Get everything back',
            'From a backup that you saved, also from another server.',
            () => restoreForm(false),
            b,
          ),
        ),
        app.state.before && undoRow(app),
      ]
        .flat()
        .filter(Boolean),
    );
    return [page.el];
  },
};
