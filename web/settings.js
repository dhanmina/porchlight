import {
  h,
  s as svg,
  icon,
  chevron,
  ask,
  bytes,
  moment,
  hourName,
  pauseButton,
  sure,
  toHeat,
  fromHeat,
  heatUnit,
  isPhone,
  command,
} from './ui.js';
import { sortable } from './drag.js';
import { saver, choice, select, toggle, number, AFTER, wordFor, sameWidth } from './rows.js';
import { watchRows } from './watch.js';
import { draw } from './chart.js';
import { colorHint, paintOf, picker } from './colors.js';
import { stylePicker } from './compare.js';

const SECTIONS = [
  ['alerts', 'Alerts', 'bell', 'These are for everything. To change them for one server, open it and press its gear.'],
  ['quiet', 'Quiet hours', 'moon', 'Sleep, unless it is something important.'],
  ['overview', 'Overview', 'list', 'Drag to change the order. Turn off what you do not want to see.'],
  ['telegram', 'Telegram', 'plane', 'Where your messages go.'],
  ['proxmox', 'Proxmox', 'boxes', 'Where the numbers of your containers and VMs come from.'],
  ['look', 'Look', 'look', 'The same on all your devices.'],
  ['checks', 'Checks and history', 'clock', 'How often it looks, and how much it remembers.'],
  ['safety', 'Password and copies', 'lock', 'Your password, and copies to get everything back.'],
];
const hasHeat = (s) => s.things.some((t) => t.heat != null || t.drives?.some((d) => d.heat != null));

// Nobody sees a page for something they do not have.
const sectionsOf = (s) =>
  SECTIONS.filter(([x]) => (x !== 'proxmox' || s.proxmox) && (x !== 'quiet' || s.telegram.connected));
const NORMAL = {
  after: 60,
  disk: 85,
  memory: 90,
  heat: 80,
  heatNvme: 70,
  heatHdd: 55,
  cpuFor: 0,
  slow: true,
  cert: true,
  backup: 8,
  remind: 60,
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
const REMIND = [
  [0, 'Never'],
  [60, 'After 1 hour'],
  [180, 'Every 3 hours'],
  [1440, 'Every day'],
];

export function settingsPage(app, id) {
  const el = h('div');
  const page = { el };
  const card = h('div', { class: 'card' });
  const show = () => {
    const sections = sectionsOf(app.state);
    const now = sections.find(([x]) => x === id);
    const [key, name, , text] = now || sections[0];
    const set = app.state.settings;
    const { word, save, say } = saver(async (change) => {
      await ask('PATCH', 'settings', change);
      await app.refresh();
    });
    const again = () => {
      fill();
    };
    const hints = {
      alerts: 'After ' + wordFor(AFTER, set.alerts.after),
      quiet: set.quiet.on ? hourName(set.quiet.from) + ' to ' + hourName(set.quiet.until) : 'Off',
      telegram: app.state.telegram.connected
        ? app.state.telegram.error
          ? 'Not working'
          : 'Connected'
        : 'Not connected',
      proxmox: app.state.proxmox ? 'Connected' : 'Not connected',
    };
    const fill = () => {
      card.replaceChildren(
        h('div', { class: 'card-top' }, h('h2', {}, name), word),
        h(
          'p',
          {},
          text,
          key === 'look' && app.state.telegram.connected && ' Your messages use the clock and temperature too.',
        ),
        h('div', {}, PARTS[key](app, save, again, say)),
      );
      sameWidth(card);
    };
    fill();
    page.title = name;
    el.replaceChildren(
      (now && h('a', { class: 'back', href: '/settings', hidden: !isPhone() }, icon('back', 20), 'Settings')) || '',
      h('h1', { class: 'head' + (now ? ' away' : '') }, 'Settings'),
      h(
        'div',
        { class: 'sides' + (now ? ' open' : '') },
        h(
          'nav',
          { class: 'menu' },
          sections.map(([x, title, shape]) =>
            h(
              'a',
              { class: 'pick', href: '/settings/' + x, 'aria-current': x === key && !(isPhone() && !now) && 'page' },
              icon(shape),
              h('span', {}, title),
              h('span', { class: 'hint' }, hints[x] || ''),
              chevron(),
            ),
          ),
        ),
        card,
      ),
    );
  };
  show();
  page.moved = (path) => {
    if (!path.startsWith('/settings')) return false;
    id = path.split('/')[2];
    show();
    scrollTo(0, 0);
    card.scrollTop = 0;
    return true;
  };
  return page;
}

// How the graphs look, with a small one that changes while you choose.
const SOME = [38, 39, 38, 40, 39, 41, 40, 38, 39, 24, 18, 17, 18, 17, 19, 18, 17, 18];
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
    h('h3', {}, 'Graphs'),
    chart,
    choice({
      name: 'Style',
      field: stylePicker(style, (v) => {
        style = v;
        show();
        save({ look: { style } });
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
        timer = setTimeout(() => save({ look: { color } }), 400);
      }),
    ),
    hint,
  );
}

const PARTS = {
  alerts(app, save, again) {
    const a = app.state.settings.alerts;
    const one = (key, name, help, show, field) =>
      choice({
        name,
        help,
        field,
        note: a[key] !== NORMAL[key] && 'Changed',
        back: 'Go back to ' + show(NORMAL[key]),
        reset: () => change(key)(NORMAL[key]),
      });
    const change = (key) => async (v, field) => {
      if (await save({ alerts: { [key]: v } }, field)) again();
    };
    const list = (key, name, options, help) =>
      one(key, name, help, (v) => wordFor(options, v), select(name, options, a[key], change(key)));
    const amount = (key, name, help) => one(key, name, help, (v) => v + '%', number(name, a[key], '%', change(key)));
    const degrees = (key, name, help) =>
      one(
        key,
        name,
        help,
        (v) => Math.round(toHeat(v)) + ' ' + heatUnit(),
        number(name, Math.round(toHeat(a[key])), heatUnit(), (v, f) => change(key)(Math.round(fromHeat(v)), f), 300),
      );
    const things = app.state.things;
    const servers = things.some((t) => t.server);
    const drives = things.flatMap((t) => t.drives || []).filter((d) => d.heat != null);
    const hot = hasHeat(app.state);
    const sites = things.some((t) => t.kind === 'website');
    return [
      list('after', 'Tell me after it is down for', AFTER),
      servers && amount('disk', 'Disk is above'),
      servers && amount('memory', 'Memory is above', 'For longer than 10 minutes'),
      hot && degrees('heat', 'CPU is hotter than'),
      drives.some((d) => d.kind !== 'hdd') && degrees('heatNvme', 'An SSD is hotter than', 'NVMe and SATA'),
      drives.some((d) => d.kind === 'hdd') && degrees('heatHdd', 'A hard drive is hotter than'),
      servers && list('cpuFor', 'CPU stays above 90%', CPU),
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
      app.state.proxmox && list('backup', 'A backup is older than', BACKUP, 'Only for your backup jobs in Proxmox'),
      list('remind', 'Remind me if it is still down', REMIND),
    ];
  },

  quiet(app, save, again) {
    const q = app.state.settings.quiet;
    const change = (part) => async (v, f) => {
      if (await save({ quiet: { [part]: v } }, f)) again();
    };
    const hours = Array.from({ length: 24 }, (_, i) => [i, hourName(i)]);
    return [
      choice({
        name: 'Use quiet hours',
        help: 'Messages still come, but without a sound',
        field: toggle('Use quiet hours', q.on, change('on')),
      }),
      q.on && choice({ name: 'From', field: select('From', hours, q.from, change('from')) }),
      q.on && choice({ name: 'Until', field: select('Until', hours, q.until, change('until')) }),
      q.on &&
        h(
          'div',
          { class: 'choice tall' },
          h('span', { class: 'strong' }, 'These still make a sound'),
          h(
            'div',
            { class: 'chips', style: 'margin-top: 12px' },
            app.state.things.map((t) => {
              const on = q.loud.includes(t.id);
              return h(
                'button',
                {
                  class: 'chip',
                  'aria-pressed': String(on),
                  onclick: () => change('loud')(on ? q.loud.filter((x) => x !== t.id) : [...q.loud, t.id]),
                },
                t.name,
              );
            }),
          ),
        ),
      choice({
        name: 'Pause everything',
        help: 'No messages at all, while you work on something big',
        field: pauseButton('', app.state.settings.paused[''] || 0, async () => {
          await app.refresh();
          again();
        }),
      }),
    ];
  },

  overview(app, save, again, say) {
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
              await ask('PATCH', 'things/' + t.id, { hidden: !v });
              row.classList.toggle('away', !v);
              await app.refresh();
              say('Saved');
            }),
          );
          return row;
        }),
      );
      sortable(list, async () => {
        const ids = [...list.children].map((row) => row.dataset.id);
        const others = app.state.things.filter((t) => !ids.includes(t.id)).map((t) => t.id);
        await ask('POST', 'order', [...ids, ...others]);
        await app.refresh();
        say('Saved');
      });
      return [h('p', { class: 'soft small', style: 'margin: 18px 0 4px' }, title), list];
    };
    return [
      group(
        'Servers',
        app.state.things.filter((t) => t.server),
      ),
      group(
        'Websites and services',
        app.state.things.filter((t) => !t.server),
      ),
      h('p', { class: 'soft small', style: 'margin: 18px 0 4px' }, 'Also show'),
      h(
        'div',
        {},
        hasHeat(app.state) && part('heat', 'Temperature', 'Beside CPU and Disk, for servers that have it'),
        part('lately', 'Lately', 'The last five things that happened'),
      ),
    ];
  },

  telegram(app, save, again, say) {
    const t = app.state.telegram;
    const link = app.state.settings.telegram;
    const wrong = h('p', { class: 'wrong-text', role: 'alert' });
    const act = (button, busy, work) => async (e) => {
      e?.preventDefault();
      const words = button.textContent;
      button.disabled = true;
      button.textContent = busy;
      wrong.textContent = '';
      try {
        await work();
      } catch (err) {
        wrong.textContent = err.message;
        button.disabled = false;
        button.textContent = words;
      }
    };
    const place = h('div');
    // Save checks the token without sending a message. Only "Send a test" sends one.
    const form = () => {
      const token = h('input', { class: 'field', type: 'password', autocomplete: 'off', required: true });
      const good = h('p', { class: 'right-text', role: 'status' });
      const bad = h('p', { class: 'wrong-text', role: 'alert' });
      const test = h('button', { class: 'button', type: 'button' }, 'Send a test');
      const button = h('button', { class: 'button main' }, 'Save');
      const code = h('div', { style: 'min-height: 64px' });
      ask('POST', 'telegram/code')
        .then((x) => code.replaceChildren(command(x.code)))
        .catch((e) => code.replaceChildren(h('p', { class: 'wrong-text' }, e.message)));
      const run = async (pressed, busy, work) => {
        if (!token.reportValidity()) return;
        const words = pressed.textContent;
        test.disabled = button.disabled = true;
        pressed.textContent = busy;
        good.textContent = bad.textContent = '';
        try {
          await work();
        } catch (e) {
          bad.textContent = e.message + (pressed === button ? ' Nothing was saved.' : '');
        }
        test.disabled = button.disabled = false;
        pressed.textContent = words;
      };
      test.addEventListener('click', () =>
        run(test, 'Sending', async () => {
          const { who, bot } = await ask('POST', 'telegram', { token: token.value, test: true });
          good.textContent = `Sent to ${who || 'you'} by @${bot}. If it arrived, press Save.`;
        }),
      );
      const send = (e) => {
        e.preventDefault();
        run(button, 'Checking', async () => {
          await ask('POST', 'telegram', { token: token.value });
          await app.refresh();
          again();
          say('Saved');
        });
      };
      return h(
        'ol',
        { class: 'steps', style: 'padding: 12px 0' },
        h(
          'li',
          {},
          h(
            'div',
            {},
            'In Telegram, open ',
            h('b', { class: 'strong' }, '@BotFather'),
            ' and send /newbot. It asks for a name, then gives you a token. A bot you already have works too.',
          ),
        ),
        h(
          'li',
          {},
          h('div', {}, 'Open your bot, press Start, and send it this code. It shows that the chat is yours.'),
          code,
        ),
        h(
          'li',
          {},
          h('div', {}, 'Put the token here.'),
          h(
            'form',
            { class: 'form', style: 'margin-top: 14px', onsubmit: send },
            h(
              'label',
              {},
              h('span', {}, 'Token'),
              h('small', {}, 'It stays on your server, in a file that only root can open. It is never shown again.'),
              token,
            ),
            good,
            bad,
            h('div', { class: 'buttons' }, button, test),
          ),
        ),
      );
    };
    if (t.connected) {
      const test = h('button', { class: 'button' }, 'Send a test');
      test.addEventListener(
        'click',
        act(test, 'Sending', async () => {
          await ask('POST', 'telegram/test');
          test.textContent = 'Sent. Look in Telegram.';
          await app.refresh();
          setTimeout(again, 4000);
        }),
      );
      return [
        choice({
          name: '@' + link.bot,
          help: t.error || (t.last ? 'Connected. Last message ' + moment(t.last) : 'Connected'),
          field: test,
        }),
        choice({
          name: 'Use another bot',
          help: 'This one keeps working until the new one is saved',
          field: h('button', { class: 'button', onclick: () => place.replaceChildren(form()) }, 'Change'),
        }),
        place,
        choice({
          name: 'Disconnect Telegram',
          help: 'No more messages. Porchlight forgets the bot.',
          field: h(
            'button',
            {
              class: 'button',
              onclick: async () => {
                if (
                  !(await sure(
                    'Disconnect Telegram?',
                    'Porchlight cannot tell you anything until you connect a bot again.',
                    'Disconnect',
                  ))
                )
                  return;
                await ask('DELETE', 'telegram');
                await app.refresh();
                again();
              },
            },
            'Disconnect',
          ),
        }),
        wrong,
      ];
    }
    return form();
  },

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
            },
          },
          'Disconnect',
        ),
      }),
    ];
  },

  look(app, save, again) {
    const l = app.state.settings.look;
    const row = (key, name, options) =>
      choice({
        name,
        field: select(name, options, l[key], async (v, f) => {
          if (await save({ look: { [key]: v } }, f)) again();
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
    const zones = Intl.supportedValuesOf?.('timeZone') || [s.zone];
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
        help: 'Using ' + bytes(app.state.size) + ' now',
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
      choice({
        name: 'Time zone',
        help: app.state.telegram.connected ? 'For quiet hours and messages' : 'For the nightly copy',
        field: select(
          'Time zone',
          zones.map((z) => [z, z.replaceAll('_', ' ')]),
          s.zone,
          (v, f) => save({ zone: v }, f),
        ),
      }),
      app.state.telegram.connected && watchRows(app),
    ];
  },

  safety(app) {
    const file = h('input', { type: 'file', accept: '.json,application/json', hidden: true });
    const wrong = h('p', { class: 'wrong-text', role: 'alert' });
    file.addEventListener('change', async () => {
      const text = await file.files[0]?.text();
      file.value = '';
      if (
        !text ||
        !(await sure(
          'Use this settings file?',
          'It replaces your list of servers and all your choices. Your history and passwords stay.',
          'Use it',
        ))
      )
        return;
      try {
        JSON.parse(text);
        const res = await fetch('/api/settings/file', {
          method: 'POST',
          body: text,
          headers: { 'Content-Type': 'application/json' },
        });
        if (!res.ok) throw new Error((await res.json()).error);
        await app.refresh();
        app.go('/');
      } catch (e) {
        wrong.textContent = e instanceof SyntaxError ? 'That is not a settings file from Porchlight.' : e.message;
      }
    });
    const change = h('div');
    const openForm = () => {
      const old = h('input', { class: 'field', type: 'password', autocomplete: 'current-password', required: true });
      const next = h('input', {
        class: 'field',
        type: 'password',
        autocomplete: 'new-password',
        required: true,
        minlength: 8,
      });
      const bad = h('p', { class: 'wrong-text', role: 'alert' });
      change.replaceChildren(
        h(
          'form',
          {
            class: 'form',
            style: 'padding: 6px 0 18px',
            onsubmit: async (e) => {
              e.preventDefault();
              try {
                await ask('POST', 'password', { old: old.value, new: next.value });
                change.replaceChildren(
                  h(
                    'p',
                    { class: 'right-text', style: 'padding-bottom: 15px' },
                    'Changed. Other devices have to sign in again.',
                  ),
                );
              } catch (err) {
                bad.textContent = err.message;
              }
            },
          },
          h('label', {}, h('span', {}, 'Old password'), old),
          h('label', {}, h('span', {}, 'New password'), next),
          bad,
          h('div', {}, h('button', { class: 'button main' }, 'Change password')),
        ),
      );
      old.focus();
    };
    return [
      choice({
        name: 'Password',
        help: 'To sign in to Porchlight',
        field: h('button', { class: 'button', onclick: openForm }, 'Change'),
      }),
      change,
      choice({
        name: 'Copy of everything',
        help: app.state.lastCopy
          ? 'Made every night. Last one on ' +
            new Date(app.state.lastCopy + 'T12:00').toLocaleDateString([], { month: 'short', day: 'numeric' })
          : 'Made every night, after 2:30',
        field: h('a', { class: 'button', href: '/api/copy', download: true }, 'Download'),
      }),
      choice({
        name: 'Your settings as a file',
        help: 'To move to a new server, or go back. No passwords inside.',
        field: h(
          'span',
          { class: 'buttons' },
          h('a', { class: 'button', href: '/api/settings/file', download: true }, 'Save'),
          h('button', { class: 'button', onclick: () => file.click() }, 'Load'),
          file,
        ),
      }),
      wrong,
      choice({
        name: 'This device',
        help: 'Porchlight ' + app.state.version,
        field: h(
          'button',
          {
            class: 'button',
            onclick: async () => {
              await ask('POST', 'logout');
              location.href = '/';
            },
          },
          'Sign out',
        ),
      }),
    ];
  },
};
