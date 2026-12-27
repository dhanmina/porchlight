// The boxes above the lists: what waits for an answer, or is easy to forget.
import { ask, clock, counted, fromProxmox, h, isForever, moment, pauseButton, pausedWords } from './ui.js';
import { aboutBackup, dayAndTime, undoRestore } from './backup.js';
import { awayOf } from './containers.js';
import { WAYS, broken, connected, openWay } from './messages.js';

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
        pauseButton(p.id, p.till, app.refresh),
      ),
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
        { class: 'button', onclick: press(app, () => ask('POST', 'no', { backup: list.map((u) => u.thing) })) },
        'That is okay',
      ),
    ),
  );
}

// After a restore, so nobody has to wonder if it worked. Messages wait until the owner looked.
export function cameBack(app) {
  const s = app.state;
  const back = s.settings.restored;
  if (!back) return null;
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
export const press = (app, work) => async (e) => {
  const button = e.currentTarget;
  button.disabled = true;
  try {
    await work();
    await app.refresh();
  } catch (err) {
    button.parentElement.after(h('p', { class: 'wrong-text', role: 'alert' }, err.message));
  }
  button.disabled = false;
};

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
            { class: 'button', onclick: press(app, () => ask('POST', 'things', [fromProxmox(g)])) },
            'Watch it',
          ),
          h('button', { class: 'button plain', onclick: press(app, () => ask('POST', 'no', { guest: g.ref })) }, 'No'),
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
              onclick: press(app, async () => {
                for (const l of list) await ask('PATCH', 'things/' + l.thing, { runsOn: server });
              }),
            },
            'Link',
          ),
          h(
            'button',
            { class: 'button plain', onclick: press(app, () => ask('POST', 'no', { link: list.map((l) => l.thing) })) },
            'No',
          ),
        ),
      );
    }),
  );
}
