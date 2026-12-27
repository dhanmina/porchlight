// "Every week by itself": a locked backup that goes to Telegram, email or Discord.
import { ask, h, sure } from './ui.js';
import { choice, openers, select, toggle } from './rows.js';
import { WAYS } from './messages.js';

const EVERY = [
  ['week', 'Every week'],
  ['month', 'Every month'],
];
export const everyWord = (every) => (every === 'month' ? 'monthly' : 'weekly');
export const dayName = (at) => new Date(at * 1000).toLocaleDateString([], { month: 'long', day: 'numeric' });
const megabytes = (n) => {
  const mb = Math.max(0.1, n / 1024 ** 2);
  return mb.toFixed(mb < 10 ? 1 : 0) + ' MB';
};

// The Overview can open the form.
let wanted = false;
export const openAuto = () => (wanted = true);

export const STOPS = {
  where: 'Choose where to send it',
  weak: 'It needs a stronger password',
  password: 'It needs your password once more',
  trying: 'Off while you are only trying this Porchlight',
  wait: 'It waits a moment',
};
// The owner has to do something first.
export const STUCK = ['where', 'weak', 'password'];
const LESS = ['', ', graphs with one number for each hour', ', without the graphs'];

function about(app) {
  const auto = app.state.settings.autoBackup;
  const { sending, stops, next } = app.state.backup;
  if (!auto) return 'Every week or month, to your Telegram, email or Discord';
  const lines = auto.to.map((way) => {
    const sent = auto.sent?.[way];
    const name = WAYS[way][0];
    if (sent?.error) return h('span', { class: 'own-line bad' }, `${name}: ${sent.error}`);
    if (!sent?.at) return null;
    return h(
      'span',
      { class: 'own-line' },
      `${name}: sent ${dayName(sent.at)}, ${megabytes(sent.size)}${LESS[sent.less || 0]}`,
    );
  });
  const now = sending
    ? 'Sending it now'
    : stops
      ? h('span', { class: STUCK.includes(stops) ? 'bad' : '' }, STOPS[stops])
      : next > app.state.now && 'The next one comes on ' + dayName(next);
  return [...lines, now && h('span', { class: 'own-line' }, now)].filter(Boolean);
}

function wayHelp(app, way, every) {
  if (way === 'email') {
    const year = app.state.backup.size * (every === 'month' ? 12 : 52);
    return `Takes about ${megabytes(year)} of your mailbox in a year`;
  }
  if (way === 'discord') return 'Everyone in the channel gets the file. Only your password opens it.';
  return app.state.settings.telegram.chat < 0
    ? 'Everyone in the group gets the file. Only your password opens it.'
    : 'Files up to 50 MB';
}

function form(app, changed, changePassword) {
  const auto = app.state.settings.autoBackup;
  const { ways, stops, size } = app.state.backup;
  if (!ways.length) {
    return h(
      'p',
      { class: 'small soft', style: 'padding-bottom: 18px' },
      'First connect Telegram, email or Discord in ',
      h('a', { href: '/settings/messages' }, 'Messages'),
      '. A file on ntfy is gone after some hours, so it cannot go there.',
    );
  }
  let to = auto?.to.length ? [...auto.to] : [ways[0]];
  let every = auto?.every || 'week';
  const helps = Object.fromEntries(ways.map((way) => [way, h('span')]));
  const tellMore = () => {
    for (const way of ways) helps[way].textContent = wayHelp(app, way, every);
  };
  tellMore();
  const needs = !auto || stops === 'password' || stops === 'weak';
  const password = h('input', {
    class: 'field',
    type: 'password',
    name: 'password',
    autocomplete: 'current-password',
    required: true,
  });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const buttons = [];
  const run = async (work) => {
    for (const b of buttons) b.disabled = true;
    wrong.textContent = '';
    try {
      if ((await work()) !== false) await changed();
    } catch (e) {
      wrong.textContent = e.message;
    }
    for (const b of buttons) b.disabled = false;
  };
  const button = (name, work, look = '') => {
    const b = h('button', { class: 'button ' + look, type: 'button', onclick: () => run(work) }, name);
    buttons.push(b);
    return b;
  };
  const save = h('button', { class: 'button main' }, needs ? 'Turn it on and send one' : 'Save');
  buttons.push(save);
  const end = h(
    'div',
    { class: 'buttons' },
    save,
    !needs && button('Send one now', () => ask('POST', 'backup/auto/now')),
    auto &&
      button('Turn it off', async () => {
        const text = 'The files that you have stay. Nobody makes new ones until you save one or turn it on again.';
        if (!(await sure('Turn it off?', text, 'Turn it off'))) return false;
        await ask('DELETE', 'backup/auto');
      }),
  );
  const warning = h('div');
  const tooWeak = () => {
    save.hidden = true;
    warning.replaceChildren(
      h(
        'p',
        { class: 'warn' },
        'The file stays in your chat or mailbox for years, so it needs a strong password. Yours is not strong enough.',
      ),
      h(
        'div',
        { class: 'buttons gap' },
        h('button', { class: 'button main', type: 'button', onclick: changePassword }, 'Change it'),
      ),
    );
  };
  password.addEventListener('input', () => {
    save.hidden = false;
    warning.replaceChildren();
  });
  return h(
    'form',
    {
      class: 'way-form auto-form',
      onsubmit: (e) => {
        e.preventDefault();
        run(async () => {
          const { weak } = await ask('PUT', 'backup/auto', { password: password.value, to, every });
          if (weak) tooWeak();
          return !weak;
        });
      },
    },
    h(
      'div',
      {},
      ways.map((way) =>
        choice({
          name: WAYS[way][0],
          help: helps[way],
          field: toggle('Send it to ' + WAYS[way][0], to.includes(way), (on) => {
            to = on ? [...to, way] : to.filter((x) => x !== way);
          }),
        }),
      ),
      choice({
        name: 'How often',
        help: `At night. A file has about ${megabytes(size)} now.`,
        field: select('How often', EVERY, every, (v) => {
          every = v;
          tellMore();
        }),
      }),
    ),
    needs &&
      h(
        'div',
        { class: 'form' },
        h(
          'label',
          {},
          h('span', {}, 'Your Porchlight password'),
          h('small', {}, 'It locks every file. Without it, nobody can open them, also not you.'),
          password,
        ),
      ),
    wrong,
    warning,
    end,
  );
}

export function autoRow(app, changePassword) {
  const place = h('div');
  const { opener, close } = openers(place, 'Cancel', 'button');
  const el = h('div', { class: 'auto-row' });
  const now = () => JSON.stringify([app.state.settings.autoBackup, app.state.backup]);
  let drawn = '';
  const make = () =>
    form(
      app,
      async () => {
        await app.refresh();
        close();
        draw();
      },
      () => {
        close();
        changePassword();
      },
    );
  const draw = () => {
    drawn = now();
    const auto = app.state.settings.autoBackup;
    const open = place.childNodes.length > 0;
    const name = !auto
      ? 'Send one by itself'
      : auto.every === 'month'
        ? 'Every month by itself'
        : 'Every week by itself';
    if (open) {
      // Somebody is typing, so only the words change.
      el.querySelector('.words small')?.replaceChildren(...[about(app)].flat());
      return;
    }
    el.replaceChildren(choice({ name, help: about(app), field: opener(auto ? 'Change' : 'Set up', make) }));
  };
  draw();
  if (wanted) {
    wanted = false;
    requestAnimationFrame(() => el.querySelector('button').click());
  }
  const tick = setInterval(() => {
    if (!el.isConnected) return clearInterval(tick);
    if (now() !== drawn) draw();
  }, 1000);
  return [el, place];
}
