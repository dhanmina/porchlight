// "If Porchlight itself stops": which devices watch it, and the commands for them.
import { ask, command, getCommand, h, span } from './ui.js';
import { openers } from './rows.js';
import { connected } from './messages.js';

// The script can send with these. It asks for what only the owner has.
const ASKS = {
  telegram: 'your bot token',
  discord: 'the webhook address',
  ntfy: 'the name from the ntfy app',
};
const wayOf = (s) => connected(s).find((w) => ASKS[w]);
const linux = (s) =>
  'Run this as root on a Linux device that is always on, like a server, a Raspberry Pi, a NAS or a router. ' +
  `It asks for ${ASKS[wayOf(s)]}.`;

function installWords(s) {
  const way = wayOf(s);
  if (way === 'telegram') return s.settings.telegram.chat;
  const { server, locked } = s.ways.ntfy;
  return [way, s.watchKey, way === 'ntfy' && server, way === 'ntfy' && locked && 'token'].filter(Boolean).join(' ');
}

// The command that makes a device watch this Porchlight.
export function watchCommand(app, text) {
  if (!wayOf(app.state)) {
    return h(
      'p',
      { class: 'small soft' },
      'The script cannot send email. Set up Telegram, Discord or ntfy in Messages, and it can use that.',
    );
  }
  return [
    h('p', { class: 'small soft' }, text),
    getCommand((get) => `${get} ${location.origin}/watch.sh | sh -s install ${installWords(app.state)}`, 'wget'),
  ];
}

export function watchRows(app) {
  const el = h('div', { class: 'choice tall' });
  const ages = [];

  const install = (text) => () => watchCommand(app, text());
  const remove = (w) => () => [
    h('p', { class: 'small soft' }, `Run this on ${w.name}, as root. Nobody tells you any more if Porchlight stops.`),
    command('porchlight-watch remove'),
    w.stopped &&
      h(
        'button',
        {
          class: 'link',
          type: 'button',
          onclick: async () => {
            await ask('DELETE', 'watchers/' + encodeURIComponent(w.name));
            await app.refresh();
            draw();
          },
        },
        `I do not have ${w.name} any more`,
      ),
  ];

  const one = (w) => {
    const place = h('div');
    const { opener: link } = openers(place);
    const words = h('small', { class: 'small soft', style: 'display: block' });
    ages.push([w.name, words]);
    return h(
      'div',
      { class: 'watcher' },
      words,
      h(
        'div',
        { class: 'links' },
        w.stopped
          ? link(
              'Set it up again',
              install(() => linux(app.state)),
            )
          : link(
              'Update it',
              install(() => `Run this on ${w.name}, as root. Press Enter when it asks for ${ASKS[wayOf(app.state)]}.`),
            ),
        link('Remove it', remove(w)),
      ),
      place,
    );
  };
  const nobody = () => {
    const place = h('div');
    return [
      h(
        'small',
        { class: 'small soft', style: 'display: block' },
        'Nobody tells you yet. Another device that is always on can do it.',
      ),
      h(
        'div',
        { class: 'links' },
        openers(place).opener(
          'Show me how',
          install(() => linux(app.state)),
        ),
      ),
      place,
    ];
  };

  const tryingOnly = () => [
    h(
      'small',
      { class: 'small soft', style: 'display: block' },
      'You are only trying this Porchlight, so your devices stay with the real one.',
    ),
  ];

  let drawn = '';
  const kind = () => JSON.stringify(app.state.watchers.map((w) => [w.name, w.stopped]));
  const draw = () => {
    drawn = kind();
    ages.length = 0;
    const list = app.state.watchers;
    el.replaceChildren(
      h('span', { class: 'strong' }, 'If Porchlight itself stops'),
      ...(app.state.settings.trying ? tryingOnly() : list.length ? list.map(one) : nobody()),
    );
    tell();
  };
  const tell = () => {
    const now = app.state.now + (Date.now() - app.state.got) / 1000;
    for (const [name, words] of ages) {
      const w = app.state.watchers.find((x) => x.name === name);
      if (!w) continue;
      const age = span(Math.max(1, now - w.last));
      words.textContent = w.stopped
        ? `${name} stopped checking ${age} ago. Is it on?`
        : `${name} tells you. It last checked ${age} ago.`;
    }
  };
  draw();
  const tick = setInterval(() => {
    if (!el.isConnected) return clearInterval(tick);
    if (kind() !== drawn) draw();
    else tell();
  }, 1000);
  return el;
}
