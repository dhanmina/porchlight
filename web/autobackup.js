// "Every week by itself": a locked backup that goes to Telegram, email or Discord.
import { ask, h, hourName, passwordBox, sure } from './ui.js';
import { choice, select, toggle } from './rows.js';
import { WAYS } from './messages.js';

const EVERY = [
  ['week', 'Every week'],
  ['month', 'Every month'],
];
export const everyWord = (every) => (every === 'month' ? 'monthly' : 'weekly');
export const dayName = (at) => new Date(at * 1000).toLocaleDateString([], { month: 'long', day: 'numeric' });
const WEEK = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
// In the time zone of Porchlight, like the hour that was chosen.
const nextName = (at, zone) => {
  const when = new Date(at * 1000);
  const day = when.toLocaleDateString([], { weekday: 'long', month: 'long', day: 'numeric', timeZone: zone });
  const hour = when.toLocaleString('en-US', { hour: 'numeric', hourCycle: 'h23', timeZone: zone });
  return `${day}, at ${hourName(+hour)}`;
};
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
const LESS = ['', ', with simpler graphs', ', without the graphs'];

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
      : next > app.state.now && 'The next one comes on ' + nextName(next, app.state.settings.zone);
  return [...lines, now && h('span', { class: 'own-line' }, now)].filter(Boolean);
}

function wayHelp(app, way, every, size) {
  const most = app.state.backup.most[way];
  if (size && most && size > most) {
    return h(
      'span',
      { class: 'warn' },
      `Your backup has ${megabytes(size)}, and ${WAYS[way][0]} takes ${Math.round(most / 1024 ** 2)} MB. Some graphs would be missing.`,
    );
  }
  if (way === 'email') {
    return size
      ? `Takes about ${megabytes(size * (every === 'month' ? 12 : 52))} of your mailbox in a year`
      : 'To your mailbox';
  }
  if (way === 'discord') return 'Everyone in the channel gets the file. Only your password opens it.';
  return app.state.settings.telegram.chat < 0
    ? 'Everyone in the group gets the file. Only your password opens it.'
    : 'Files up to 50 MB';
}

function form(app, changed, changePassword, typed = '') {
  const auto = app.state.settings.autoBackup;
  const { ways, stops } = app.state.backup;
  let { size } = app.state.backup;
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
  const today = new Date();
  const normalDay = () => (every === 'month' ? Math.min(today.getDate(), 28) : today.getDay() || 7);
  let day = auto?.day || normalDay();
  let hour = auto?.hour ?? 3;
  const dayPlace = h('span');
  const drawDay = () => {
    const days =
      every === 'month'
        ? Array.from({ length: 28 }, (_, i) => [i + 1, 'Day ' + (i + 1)])
        : WEEK.map((name, i) => [i + 1, name]);
    dayPlace.replaceChildren(select('Day', days, day, (v) => (day = +v)));
  };
  drawDay();
  const helps = Object.fromEntries(ways.map((way) => [way, h('span')]));
  const often = h('span');
  const tellMore = () => {
    for (const way of ways) helps[way].replaceChildren(wayHelp(app, way, every, size));
    const where = ways.length > 1 ? '' : `To ${WAYS[ways[0]][0]}. `;
    often.textContent =
      where + (size ? `A file has ${megabytes(size)} now.` : size === 0 ? '' : 'Counting how big a file is.');
    if (ways.length === 1 && size > (app.state.backup.most[ways[0]] || Infinity))
      often.replaceChildren(where, helps[ways[0]]);
  };
  tellMore();
  if (!size) {
    ask('GET', 'backup/size')
      .then((x) => (size = x.size))
      .catch(() => (size = 0))
      .then(tellMore);
  }
  const needs = !auto || stops === 'password' || stops === 'weak';
  const { input: password, box } = passwordBox({ autocomplete: 'current-password', value: typed });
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
  const send = async (anyway) => {
    const { weak, good } = await ask('PUT', 'backup/auto', { password: password.value, to, every, day, hour, anyway });
    if (!weak && !good) return true;
    save.hidden = true;
    const change = h('button', { class: 'button main', type: 'button', onclick: changePassword }, 'Change it');
    warning.replaceChildren(
      h(
        'p',
        { class: 'warn' },
        good
          ? 'Your password is good, but not strong. Someone who gets this file has years to guess it. One more word makes it much safer.'
          : 'Your password is easy to guess, and this file stays in your chat or mailbox for years. Change it first.',
      ),
      h('div', { class: 'buttons gap' }, change, good && button('Send it anyway', () => send(true))),
    );
    return false;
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
        run(() => send(false));
      },
    },
    h(
      'div',
      {},
      (ways.length > 1 ? ways : []).map((way) =>
        choice({
          name: WAYS[way][0],
          help: helps[way],
          field: toggle('Send it to ' + WAYS[way][0], to.includes(way), (on) => {
            to = on ? [...to, way] : to.filter((x) => x !== way);
          }),
        }),
      ),
      choice({
        name: 'When',
        help: often,
        field: h(
          'span',
          { class: 'when-boxes' },
          select('How often', EVERY, every, (v) => {
            every = v;
            day = normalDay();
            drawDay();
            tellMore();
          }),
          dayPlace,
          select(
            'Time',
            Array.from({ length: 24 }, (_, i) => [i, hourName(i)]),
            hour,
            (v) => (hour = +v),
          ),
        ),
      }),
      ways.length < 3 &&
        h('p', { class: 'small' }, h('a', { href: '/settings/messages' }, 'Connect another place to send it to')),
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
          box,
        ),
      ),
    wrong,
    warning,
    end,
  );
}

export function autoRow(app, page, changePassword) {
  const el = h('div', { class: 'auto-row' });
  const now = () => JSON.stringify([app.state.settings.autoBackup, app.state.backup]);
  const title = () => {
    const auto = app.state.settings.autoBackup;
    return !auto ? 'Send one by itself' : auto.every === 'month' ? 'Every month by itself' : 'Every week by itself';
  };
  let drawn = '';
  const open = (typed) => {
    const done = async () => {
      await app.refresh();
      page.back();
    };
    const make = () => form(app, done, () => changePassword(open), typed);
    page.open(title(), app.state.settings.autoBackup ? '' : about(app), make, el.querySelector('button'));
  };
  const draw = () => {
    drawn = now();
    const word = app.state.settings.autoBackup ? 'Change' : 'Set up';
    const button = h('button', { class: 'button', type: 'button', onclick: () => open() }, word);
    el.replaceChildren(choice({ name: title(), help: about(app), field: button }));
  };
  draw();
  if (wanted) {
    wanted = false;
    requestAnimationFrame(() => open());
  }
  const tick = setInterval(() => {
    if (!el.isConnected) return clearInterval(tick);
    if (now() !== drawn && !page.isOpen()) draw();
  }, 1000);
  return el;
}
