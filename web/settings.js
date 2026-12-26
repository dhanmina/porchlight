import {
  h,
  icon,
  chevron,
  ask,
  bytes,
  moment,
  hourName,
  pauseButton,
  sure,
  getCommand,
  toHeat,
  fromHeat,
  heatUnit,
  isPhone,
} from './ui.js';
import { sortable } from './drag.js';
import { saver, choice, select, toggle, number, AFTER, wordFor } from './rows.js';

const SECTIONS = [
  ['alerts', 'Alerts', 'bell', 'These are for everything. To change them for one server, open it and press its gear.'],
  ['quiet', 'Quiet hours', 'moon', 'Sleep, unless it is something important.'],
  ['overview', 'Overview', 'list', 'Drag to change the order. Turn off what you do not want to see.'],
  ['telegram', 'Telegram', 'plane', 'Where your messages go.'],
  ['proxmox', 'Proxmox', 'boxes', 'Where the numbers of your containers and VMs come from.'],
  ['look', 'Look', 'look', 'How Porchlight looks on your devices.'],
  ['checks', 'Checks and history', 'clock', 'How often it looks, and how much it remembers.'],
  ['safety', 'Password and copies', 'lock', 'Your password, and copies to get everything back.'],
];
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
    const now = SECTIONS.find(([x]) => x === id);
    const [key, name, , text] = now || SECTIONS[0];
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
    const fill = () =>
      card.replaceChildren(
        h('div', { class: 'card-top' }, h('h2', {}, name), word),
        h('p', {}, text),
        h('div', {}, PARTS[key](app, save, again, say)),
      );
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
          SECTIONS.map(([x, title, shape]) =>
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
    return [
      list('after', 'Tell me after it is down for', AFTER),
      amount('disk', 'Disk is above'),
      amount('memory', 'Memory is above', 'For longer than 10 minutes'),
      degrees('heat', 'CPU is hotter than'),
      degrees('heatNvme', 'An SSD is hotter than', 'NVMe and SATA'),
      degrees('heatHdd', 'A hard drive is hotter than'),
      list('cpuFor', 'CPU stays above 90%', CPU),
      one(
        'slow',
        'A website is slower than usual',
        'Three times slower than in the last week',
        () => 'on',
        toggle('A website is slower than usual', a.slow, change('slow')),
      ),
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
        app.state.things.some((t) => t.host) &&
          part('heat', 'Temperature', 'Beside CPU and Disk, for servers that have it'),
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
          good.textContent = `Sent to ${who || 'you'} by @${bot}. Did it arrive?`;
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
        h('li', {}, h('div', {}, 'Open your bot and send it any message, like “hi”.')),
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
              h('small', {}, 'It stays on your server and is never shown again.'),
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
          test.textContent = 'Sent';
          await app.refresh();
          setTimeout(again, 1500);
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
      row('heat', 'Temperature in', [
        ['c', 'Celsius'],
        ['f', 'Fahrenheit'],
      ]),
    ];
  },

  checks(app, save) {
    const s = app.state.settings;
    const place = h('div', { style: 'flex: 1 0 100%' });
    const chat = s.telegram.chat;
    const showWatch = () =>
      place.replaceChildren(
        ...(chat
          ? [
              h(
                'p',
                { class: 'small soft' },
                'Run this as root on any other Linux device that is always on: a server, a Raspberry Pi, a NAS or a router. It asks for your bot token. To update it later, run it again.',
              ),
              getCommand(
                (get) => `${get} ${location.origin}/watch.sh > /tmp/watch.sh && sh /tmp/watch.sh install ${chat}`,
                'wget',
              ),
            ]
          : [h('p', { class: 'small warn strong' }, 'Connect Telegram first.')]),
      );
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
        help: 'For quiet hours and messages',
        field: select(
          'Time zone',
          zones.map((z) => [z, z.replaceAll('_', ' ')]),
          s.zone,
          (v, f) => save({ zone: v }, f),
        ),
      }),
      h(
        'div',
        { class: 'choice' },
        h(
          'span',
          { class: 'words' },
          h('span', { class: 'strong' }, 'If Porchlight itself stops'),
          h('small', {}, 'Any other device that is always on can tell you'),
        ),
        h('button', { class: 'button', onclick: showWatch }, 'Show me how'),
        place,
      ),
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
