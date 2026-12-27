// After a backup opened on a new Porchlight: is it the only one now, and what still sends to the
// old one? It never guesses. A line goes away when it really works.
import { ask, clock, command, counted, h, icon, scriptCommand, sure } from './ui.js';
import { openers } from './rows.js';
import { backLink } from './nav.js';
import { awayOf } from './containers.js';
import { connected } from './messages.js';
import { aboutBackup } from './backup.js';
import { watchCommand } from './watch.js';

const answer = (word) => ask('POST', 'move', { answer: word });
const MOST = 8;

// Everything that still needs the owner, each with a key that stays the same.
function leftOf(s) {
  const { move } = s.settings;
  const nameOf = (id) => s.things.find((t) => t.id === id)?.name;
  const scripts = (move.scripts || []).filter(nameOf);
  const out = [];
  if (!move.oldOff) out.push({ key: 'old', kind: 'old' });
  for (const id of scripts) out.push({ key: 'script ' + id, kind: 'script', id, name: nameOf(id) });
  for (const name of move.watchers || []) out.push({ key: 'watcher ' + name, kind: 'watcher', name });
  const away = awayOf(s).length;
  if (away) out.push({ key: 'away ' + away, kind: 'away', away });
  const proxmox = s.things.find((t) => t.kind === 'proxmox' && t.status === 'unknown');
  if (proxmox) out.push({ key: 'proxmox ' + proxmox.why, kind: 'proxmox', why: proxmox.why });
  for (const t of s.things) {
    if (!['down', 'trying'].includes(t.status) || t.kind === 'container' || scripts.includes(t.id)) continue;
    out.push({ key: 'thing ' + t.id + t.why, kind: 'thing', id: t.id, name: t.name, why: t.why });
  }
  return out;
}

export function moveCard(app, press) {
  const s = app.state;
  const { move, restored, trying, holdUntil } = s.settings;
  const card = (words, ...buttons) =>
    h(
      'div',
      { class: 'card notice', role: 'status' },
      h('span', { class: 'say' }, words),
      h('span', { class: 'buttons' }, buttons),
    );
  const strong = (text) => h('b', { class: 'strong' }, text);
  const soft = (text) => h('span', { class: 'soft' }, text);
  const button = (name, word, look = '') =>
    h('button', { class: 'button ' + look, onclick: press(app, () => answer(word)) }, name);
  if (trying) {
    const real = async () => {
      const text = 'It starts to send messages in one hour. Turn the other Porchlight off, or they come twice.';
      if (await sure('Use this one for real?', text, 'Use it', 'main')) await answer('real');
    };
    return card(
      [strong('You are only trying this one. '), soft('It sends no messages and no backups.')],
      h('button', { class: 'button', onclick: press(app, real) }, 'Use it for real'),
    );
  }
  const waits = holdUntil > s.now;
  if (restored?.new && waits) {
    return h(
      'div',
      { class: 'card notice ask', role: 'status' },
      h(
        'span',
        { class: 'say' },
        strong('Everything is back. '),
        soft(`From the backup of ${aboutBackup(restored)}.`),
        h('b', { class: 'strong own-line gap' }, 'Is this your only Porchlight now?'),
      ),
      h('span', { class: 'buttons' }, button('Yes, I moved', 'moved'), button('No, I am only trying it', 'trying')),
    );
  }
  if (!move) return null;
  const left = leftOf(s).length;
  if (!left) return card([strong('Everything arrived. '), soft('Your move is done.')], button('Okay', 'done'));
  const quiet = waits && connected(s).length > 0;
  return card(
    [
      strong(`${counted(left, 'thing still needs', 'things still need')} you after the move. `),
      quiet && soft(`Messages wait until ${clock(holdUntil)}.`),
    ],
    h('a', { class: 'button', href: '/move' }, 'Finish the move'),
    quiet && button('Start messages now', 'messages', 'plain'),
  );
}

export function movePage(app) {
  const el = h('div', { class: 'move' });
  const list = h('div', { class: 'card rows' });
  const words = h('p', { class: 'soft' });
  const end = h('div', { class: 'buttons gap' });
  const rows = new Map();
  let drawn = '';

  const row = (title, help, field, place) =>
    h(
      'div',
      {},
      h(
        'div',
        { class: 'choice' },
        h('span', { class: 'words' }, h('span', { class: 'strong' }, title), help && h('small', {}, help)),
        h('span', { class: 'buttons' }, field),
      ),
      place,
    );
  const act = (work) => async (e) => {
    const button = e.currentTarget;
    button.disabled = true;
    try {
      await work();
      await app.refresh();
      draw();
    } catch (err) {
      button.closest('.choice').after(h('p', { class: 'wrong-text', role: 'alert' }, err.message));
    }
    button.disabled = false;
  };
  const show = (make) => {
    const place = h('div', { class: 'way-form' });
    return [openers(place, 'Close', 'button').opener('Show me how', make), place];
  };
  const make = {
    old() {
      const [how, place] = show(() => [
        h('p', { class: 'small soft' }, 'If it runs in Docker, run this on the old server. Its data stays there.'),
        command('docker stop porchlight-updater porchlight'),
      ]);
      const done = h('button', { class: 'button', type: 'button', onclick: act(() => answer('off')) }, 'It is off');
      return row('Turn the old Porchlight off', 'Or every message comes twice', [how, done], place);
    },
    script(x) {
      const how = async () => [
        h('p', { class: 'small soft' }, `Run this on ${x.name}, as root.`),
        scriptCommand((await ask('POST', `things/${x.id}/script`)).key),
      ];
      return row(x.name + ' sends its numbers to the old address', 'One command changes that', ...show(how));
    },
    watcher(x) {
      return row(
        x.name + ' still watches the old Porchlight',
        'If this one stops, nobody tells you',
        ...show(() => watchCommand(app, `Run this on ${x.name}, as root.`)),
      );
    },
    away(x) {
      return row(
        counted(x.away, 'container is', 'containers are') + ' not here yet',
        x.away === 1
          ? 'Start it on this server, and its history goes on'
          : 'Start them on this server, and their history goes on',
        h('a', { class: 'button', href: '/containers' }, 'Open the list'),
      );
    },
    proxmox(x) {
      return row(
        'Porchlight cannot ask Proxmox',
        x.why,
        h('a', { class: 'button', href: '/settings/proxmox' }, 'Open its settings'),
      );
    },
    thing(x) {
      return row(
        'Porchlight cannot reach ' + x.name,
        x.why,
        h('a', { class: 'button', href: '/thing/' + x.id }, 'Open it'),
      );
    },
  };

  const draw = () => {
    const { move, trying } = app.state.settings;
    const left = move && !trying ? leftOf(app.state) : [];
    const key = JSON.stringify([left, Boolean(move), trying]);
    if (key === drawn) return;
    drawn = key;
    // What is open in a row stays open when another one goes away.
    for (const old of rows.keys()) if (!left.some((x) => x.key === old)) rows.delete(old);
    for (const x of left) if (!rows.has(x.key)) rows.set(x.key, make[x.kind](x));
    const shown = left.slice(0, MOST).map((x) => rows.get(x.key));
    if (left.length > MOST) {
      shown.push(
        h('p', { class: 'soft small gap' }, `And ${left.length - MOST} more. They come up here one after another.`),
      );
    }
    if (!left.length)
      shown.push(
        h(
          'p',
          { class: 'arrived' },
          icon('check'),
          move && !trying ? 'Everything arrived.' : 'There is nothing to do here.',
        ),
      );
    list.replaceChildren(...shown);
    words.textContent = left.length ? 'A line goes away by itself when it works.' : '';
    end.replaceChildren(
      move && !trying
        ? h(
            'button',
            {
              class: 'button' + (left.length ? '' : ' main'),
              type: 'button',
              onclick: async () => {
                const text = 'This list goes away. Everything else stays like it is.';
                if (left.length && !(await sure('Finished anyway?', text, 'Finish', 'main'))) return;
                await answer('done');
                await app.refresh();
                app.go('/', { instead: true });
              },
            },
            left.length ? 'I do not need the rest' : 'Done',
          )
        : '',
    );
  };
  draw();
  el.append(backLink('/', 'Overview'), h('h1', { class: 'head' }, 'Finish the move'), words, list, end);
  return { el, title: 'Finish the move', name: 'Finish the move', fresh: draw };
}
