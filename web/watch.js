// "If Porchlight itself stops": which devices watch it, and the commands for them.
import { ask, command, getCommand, h, span } from './ui.js';
import { oneCommand } from './rows.js';

const LINUX =
  'Run this as root on a Linux device that is always on, like a server, a Raspberry Pi, a NAS or a router. It asks for your bot token.';

export function watchRows(app) {
  const el = h('div', { class: 'choice tall' });
  const ages = [];

  const install = (text) => () => {
    const chat = app.state.settings.telegram.chat;
    if (!chat) return h('p', { class: 'small warn strong' }, 'Connect Telegram first.');
    return [
      h('p', { class: 'small soft' }, text),
      getCommand(
        (get) => `${get} ${location.origin}/watch.sh > /tmp/watch.sh && sh /tmp/watch.sh install ${chat}`,
        'wget',
      ),
    ];
  };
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
    const link = oneCommand(place);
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
          ? link('Set it up again', install(LINUX))
          : link('Update it', install(`Run this on ${w.name}, as root. Press Enter when it asks for the token.`)),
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
      h('div', { class: 'links' }, oneCommand(place)('Show me how', install(LINUX))),
      place,
    ];
  };

  let drawn = '';
  const kind = () => JSON.stringify(app.state.watchers.map((w) => [w.name, w.stopped]));
  const draw = () => {
    drawn = kind();
    ages.length = 0;
    const list = app.state.watchers;
    el.replaceChildren(
      h('span', { class: 'strong' }, 'If Porchlight itself stops'),
      ...(list.length ? list.map(one) : nobody()),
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
