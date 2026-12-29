// The boxes above the lists: what waits for an answer, or is easy to forget.
import { ask, clock, counted, day, fromProxmox, h, isForever, moment, pausedWords, span } from './ui.js';
import { aboutBackup, dayAndTime, undoRestore } from './backup.js';
import { STOPS, STUCK, dayName, everyWord, openAuto } from './autobackup.js';
import { awayOf } from './containers.js';
import { pauseButton } from './pause.js';
import { notSaved, tell } from './toast.js';
import { WAYS, broken, connected, openWay } from './messages.js';
import { moveCard } from './move.js';
import { openSave } from './settings.js';

// A pause without an end is easy to forget, so it stays on the page.
export function pauses(app) {
  const s = app.state;
  const all = s.settings.paused[''] > s.now;
  const list = all
    ? [{ id: '', name: 'Everything', till: s.settings.paused[''] }]
    : s.things
        .filter((t) => isForever(s.settings.paused[t.id] || 0))
        .map((t) => ({ id: t.id, name: t.name, till: s.settings.paused[t.id] }));
  if (!list.length) return null;
  return h(
    'div',
    { class: 'card rows offers' },
    list.map((p) =>
      h(
        'div',
        { class: 'choice' },
        h(
          'span',
          { class: 'words' },
          h('span', { class: 'strong' }, p.name + ' is paused'),
          h('small', {}, `No messages ${pausedWords(p.till)}`),
        ),
        pauseButton(p.id, p.till, app.refresh, p.name),
      ),
    ),
  );
}

// Porchlight or the whole server was off. It goes away by itself after a week.
export function nobodyChecked(app) {
  const { away, now } = app.state;
  if (!away) return null;
  const { times, long, start, end, why } = away;
  const at = (t, near) => (day(t) === day(near) ? clock(t) : moment(t));
  const until = at(end, day(start) === day(now) ? now : start);
  return h(
    'div',
    { class: 'card notice', role: 'status' },
    h(
      'span',
      {},
      h(
        'b',
        { class: 'strong' },
        (why === 'server' ? 'Your server was off' : 'Porchlight was off') + (times > 1 ? ` ${times} times. ` : '. '),
      ),
      h(
        'span',
        { class: 'soft' },
        `For ${span(long)}${times > 1 ? ' together' : ''}, from ${at(start, now)} to ${until}. Nothing was checked in that time.`,
      ),
    ),
    h('button', { class: 'button plain', type: 'button', onclick: press(app, () => ask('POST', 'away/okay')) }, 'Okay'),
  );
}

// Drives that had broken places before Porchlight saw them. One quiet line, and no message.
export function oldHealth(app) {
  const ids = app.state.oldHealth;
  const things = [...new Set(ids)].map((id) => app.state.things.find((t) => t.id === id)).filter(Boolean);
  if (!things.length) return null;
  const n = ids.length;
  return h(
    'div',
    { class: 'card notice' },
    h(
      'span',
      {},
      h(
        'b',
        { class: 'strong' },
        n === 1
          ? `A drive in ${things[0].name} already has broken places. `
          : `${n} drives already have broken places. `,
      ),
      h('span', { class: 'soft' }, 'You get a message if it gets worse.'),
    ),
    h(
      'span',
      { class: 'buttons' },
      things.map((t) =>
        h('a', { class: 'button', href: '/thing/' + t.id }, things.length > 1 ? 'See ' + t.name : 'See it'),
      ),
      h('button', { class: 'button plain', onclick: press(app, () => ask('POST', 'health/okay'), NO_MORE) }, 'Okay'),
    ),
  );
}

// These are in no backup job. It only asks people who have backup jobs.
export function unsaved(app) {
  const list = app.state.unsaved
    .map((u) => ({ ...u, name: app.state.things.find((t) => t.id === u.thing)?.name }))
    .filter((u) => u.name);
  if (!list.length) return null;
  const names = list.map((u) => u.name);
  const all = names.length > 1 ? names.slice(0, -1).join(', ') + ' and ' + names.at(-1) : names[0];
  const last =
    list.length > 1
      ? ''
      : list[0].last
        ? `Its last backup is from ${moment(list[0].last)}. `
        : 'It has no backup from the last month. ';
  return h(
    'div',
    { class: 'card rows offers' },
    h(
      'div',
      { class: 'choice' },
      h(
        'span',
        { class: 'words' },
        h('span', { class: 'strong' }, `${all} ${names.length > 1 ? 'are' : 'is'} in no backup job`),
        h(
          'small',
          {},
          last + 'Add it in Proxmox: Datacenter, then Backup.'.replace('it', names.length > 1 ? 'them' : 'it'),
        ),
      ),
      h(
        'button',
        {
          class: 'button',
          onclick: press(app, () => ask('POST', 'no', { backup: list.map((u) => u.thing) }), NO_MORE),
        },
        'That is okay',
      ),
    ),
  );
}

// After a restore, so nobody has to wonder if it worked. Messages wait until the owner looked.
export function cameBack(app) {
  const s = app.state;
  const back = s.settings.restored;
  if (!back || back.new || s.settings.trying || s.settings.move) return moveCard(app, press);
  const okay = (word) =>
    h('button', { class: 'button', onclick: press(app, () => ask('POST', 'no', { restored: true })) }, word);
  if (back.undone) {
    return h(
      'div',
      { class: 'card notice', role: 'status' },
      h('span', {}, h('b', { class: 'strong' }, `Everything is like on ${dayAndTime(back.at)} again.`)),
      okay('Okay'),
    );
  }
  const waits = connected(s).length > 0 && s.settings.holdUntil > s.now;
  const away = awayOf(s).length;
  return h(
    'div',
    { class: 'card notice', role: 'status' },
    h(
      'span',
      {},
      h('b', { class: 'strong' }, 'Everything is back. '),
      h('span', { class: 'soft' }, `From the backup of ${aboutBackup(back)}. `),
      away > 0 && h('a', { href: '/containers' }, `${counted(away, 'container is', 'containers are')} not here yet`),
      away > 0 && h('span', { class: 'soft' }, '. '),
      waits &&
        h('span', { class: 'soft' }, `Messages wait until ${clock(s.settings.holdUntil)}, so you can look first.`),
    ),
    h(
      'span',
      { class: 'buttons' },
      okay(waits ? 'Looks right' : 'Okay'),
      s.before && h('button', { class: 'button plain', onclick: press(app, () => undoRestore(s.before)) }, 'Undo'),
    ),
  );
}

// Nothing is broken, there is only no fresh backup.
export function backupCanWait(app) {
  const { backup } = app.state;
  return !STUCK.includes(backup.stops) && !backup.fails.length && !backup.tight.length;
}

// The backup that goes out by itself does not work, or there was none for a month.
export function backups(app) {
  const { settings, backup } = app.state;
  const card = (title, text, ...buttons) =>
    h(
      'div',
      { class: 'card notice' },
      h('span', {}, h('b', { class: 'strong' }, title + ' '), h('span', { class: 'soft' }, text)),
      h('span', { class: 'buttons' }, buttons),
    );
  const there = (name, open) => h('a', { class: 'button', href: '/settings/safety', onclick: open }, name);
  const [way] = backup.fails;
  if (STUCK.includes(backup.stops)) {
    return card(
      `Your ${everyWord(settings.autoBackup.every)} backup is not going out.`,
      STOPS[backup.stops] + '.',
      there('Open its settings', openAuto),
    );
  }
  if (way) {
    const kind = everyWord(settings.autoBackup.every);
    return card(
      `Your ${kind} backup did not go to ${WAYS[way][0]}.`,
      settings.autoBackup.sent[way].error,
      there('Open its settings', openAuto),
    );
  }
  const [tight] = backup.tight;
  if (tight) {
    const over = backup.size > backup.most[tight];
    const place = tight === 'email' ? 'your email' : WAYS[tight][0];
    return card(
      `Your backup is ${over ? '' : 'almost '}too big for ${place}.`,
      over ? 'Some graphs are missing there.' : 'Soon some graphs will be missing there.',
      there('Choose another place', openAuto),
      h(
        'button',
        { class: 'button plain', onclick: press(app, () => ask('POST', 'backup/auto/okay'), NO_MORE) },
        'Okay',
      ),
    );
  }
  if (!backup.old) return null;
  return card(
    settings.savedAt ? `Your last backup is from ${dayName(settings.savedAt)}.` : 'You have no backup yet.',
    settings.savedAt
      ? 'A fresh one also has everything since then.'
      : 'With one, you get everything back after a broken disk.',
    backup.ways.length > 0 && there('Send it every week', openAuto),
    there('Save one', openSave),
    h(
      'button',
      { class: 'button plain', onclick: press(app, () => ask('PATCH', 'settings', { noAskSave: true }), NO_MORE) },
      'Do not ask',
    ),
  );
}

// A new Porchlight says once what it found by itself.
export function lookingAround(app) {
  const s = app.state.settings;
  if (s.docker.first) {
    return h(
      'div',
      { class: 'card notice soft', role: 'status' },
      'Looking for what runs on this server. This takes about 15 seconds.',
    );
  }
  const f = s.found;
  if (!f) return null;
  const count = (n, word) => n > 0 && `${n} ${word}${n === 1 ? '' : 's'}`;
  const parts = [f.server && 'this server', count(f.containers, 'container'), count(f.apps, 'app')].filter(Boolean);
  const all = parts.length > 1 ? parts.slice(0, -1).join(', ') + ' and ' + parts.at(-1) : parts[0];
  const many = parts.length > 1 || f.containers + f.apps > 1;
  return h(
    'div',
    { class: 'card notice' },
    h('span', {}, `Porchlight found ${all}, and watches ${many ? 'them' : 'it'} now.`),
    h(
      'span',
      { class: 'buttons' },
      f.containers + f.apps > 0 && h('a', { class: 'button', href: '/containers' }, 'Change'),
      h('button', { class: 'button plain', onclick: press(app, () => ask('POST', 'no', { found: true })) }, 'Okay'),
    ),
  );
}

export function notice(app) {
  const s = app.state;
  if (s.things.length === 1) return null;
  if (!connected(s).length) {
    if (s.settings.noMessages) return null;
    return h(
      'div',
      { class: 'card notice' },
      h('span', {}, h('b', { class: 'strong' }, 'When something is wrong, where should Porchlight tell you?')),
      h(
        'span',
        { class: 'buttons' },
        Object.entries(WAYS).map(([way, [name]]) =>
          h('a', { class: 'button', href: '/settings/messages', onclick: () => openWay(way) }, name),
        ),
        h(
          'button',
          {
            class: 'button plain',
            onclick: async () => {
              await ask('PATCH', 'settings', { noMessages: true });
              await app.refresh();
            },
          },
          'No messages',
        ),
      ),
    );
  }
  const bad = broken(s);
  if (bad.length) {
    return h(
      'div',
      { class: 'card notice' },
      h(
        'span',
        {},
        h('b', { class: 'strong' }, `${WAYS[bad[0]][0]} is not working. `),
        h('span', { class: 'soft' }, s.ways[bad[0]].error),
      ),
      h('a', { class: 'button', href: '/settings/messages' }, 'Open its settings'),
    );
  }
  return null;
}

// press runs what a button does. If it fails, the button says why.
// card is what the corner says when it worked.
export const press = (app, work, card) => async (e) => {
  const button = e.currentTarget;
  button.disabled = true;
  try {
    await work();
    await app.refresh();
    if (card) tell(card);
  } catch (err) {
    notSaved(err.message);
  }
  button.disabled = false;
};
export const NO_MORE = { title: 'Okay, it does not ask again' };

// Something new is in Proxmox. Never add it without asking.
export function freshGuests(app) {
  const list = app.state.fresh;
  if (!list.length) return null;
  const TYPE = { lxc: 'container', qemu: 'VM', node: 'host' };
  return h(
    'div',
    { class: 'card rows offers' },
    list.map((g) =>
      h(
        'div',
        { class: 'choice' },
        h(
          'span',
          { class: 'words' },
          h('span', { class: 'strong' }, 'New in Proxmox: ' + (g.name || g.ref)),
          h('small', {}, `A ${TYPE[g.type]}${g.up ? '' : ', off now'}. Watch it?`),
        ),
        h(
          'span',
          { class: 'buttons' },
          h(
            'button',
            {
              class: 'button',
              onclick: press(app, () => ask('POST', 'things', [fromProxmox(g)]), {
                title: `${g.name || g.ref} is watched now`,
              }),
            },
            'Watch it',
          ),
          h(
            'button',
            { class: 'button plain', onclick: press(app, () => ask('POST', 'no', { guest: g.ref }), NO_MORE) },
            'No',
          ),
        ),
      ),
    ),
  );
}

// Apps that seem to run on a server, but are not linked to it.
export function links(app) {
  const servers = Map.groupBy(app.state.links, (l) => l.server);
  if (!servers.size) return null;
  const nameOf = (id) => app.state.things.find((t) => t.id === id)?.name;
  return h(
    'div',
    { class: 'card rows offers' },
    [...servers].map(([server, list]) => {
      const names = list.map((l) => nameOf(l.thing));
      const link = async (to) => {
        for (const l of list) await ask('PATCH', 'things/' + l.thing, { runsOn: to });
      };
      const all = names.length > 1 ? names.slice(0, -1).join(', ') + ' and ' + names.at(-1) : names[0];
      return h(
        'div',
        { class: 'choice' },
        h(
          'span',
          { class: 'words' },
          h(
            'span',
            { class: 'strong' },
            `${all} ${names.length > 1 ? 'look like they run' : 'looks like it runs'} on ${nameOf(server)}`,
          ),
          h(
            'small',
            {},
            `Link ${names.length > 1 ? 'them' : 'it'}, and when ${nameOf(server)} goes down, you hear only about ${nameOf(server)}`,
          ),
        ),
        h(
          'span',
          { class: 'buttons' },
          h(
            'button',
            {
              class: 'button',
              onclick: press(app, () => link(server), {
                title: `${all} ${names.length > 1 ? 'run' : 'runs'} on ${nameOf(server)} now`,
                undo: async () => {
                  await link('');
                  await app.refresh();
                  return `${all}: not linked`;
                },
              }),
            },
            'Link',
          ),
          h(
            'button',
            {
              class: 'button plain',
              onclick: press(app, () => ask('POST', 'no', { link: list.map((l) => l.thing) }), NO_MORE),
            },
            'No',
          ),
        ),
      );
    }),
  );
}

// The key of the codes never leaves a server, so after a move it is off.
export function codeGone(app) {
  const { settings, second } = app.state;
  if (!settings.hadCode || second.on) return null;
  return h(
    'div',
    { class: 'card notice' },
    h(
      'span',
      {},
      h('b', { class: 'strong' }, 'The code at sign-in is off. '),
      h('span', { class: 'soft' }, 'It stayed on the old server. Turn it on again here.'),
    ),
    h(
      'div',
      { class: 'buttons' },
      h('a', { class: 'button', href: '/settings/safety' }, 'Open its settings'),
      h(
        'button',
        {
          class: 'button plain',
          type: 'button',
          onclick: async () => {
            await ask('POST', 'no', { code: true });
            await app.refresh();
          },
        },
        'Leave it off',
      ),
    ),
  );
}
