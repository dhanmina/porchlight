// The Docker containers beside Porchlight: the list of them, and where you choose which ones to watch.
import { ask, chevron, h, statusOf, sure } from './ui.js';
import { backLink } from './nav.js';
import { choice, toggle } from './rows.js';
import { notSaved, tell } from './toast.js';

export const containersOf = (s) => s.things.filter((t) => t.kind === 'container');
// They came back from a backup, but Docker does not have them on this server yet.
export const awayOf = (s) => containersOf(s).filter((t) => t.status === 'away');
const isBroken = (t) => t.status === 'down' || t.status === 'trying';

// "12 are running", or "11 of 12 are running". What is okay to be off does not count as missing.
function countWords(all) {
  const away = all.filter((t) => t.status === 'away').length;
  const here = all.filter((t) => t.status !== 'away');
  if (!away) return runningWords(here);
  const words = `${away} not here yet`;
  return here.length ? `${runningWords(here).replace(/ (is|are) running/, ' running')}, ${words}` : words;
}

function runningWords(list) {
  const on = list.filter((t) => t.status === 'working' || t.status === 'paused').length;
  const all = list.filter((t) => t.status !== 'off').length;
  if (list.every((t) => t.status === 'unknown' || t.status === 'new')) return 'Asking Docker';
  if (on === all) return all === 1 ? '1 is running' : all + ' are running';
  return `${on} of ${all} ${all === 1 ? 'is' : 'are'} running`;
}

// The page changes only when something changed, so nothing jumps under your finger.
export function containersPage(app, first) {
  const body = h('div');
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  let data = null;
  let left = false;
  let timer = 0;
  let last = '';
  let chosen = null; // names, before the first time
  let apps = null; // what the first look found, so a switch can bring one back
  const on = () => app.state.settings.docker.watch;

  const run = async (work, title) => {
    wrong.textContent = '';
    try {
      await work();
      await app.refresh();
      await load();
      if (title) tell({ title });
    } catch (e) {
      notSaved(e.message);
    }
    draw(true);
  };
  const send = (change, title) => run(() => ask('POST', 'containers', change), title);
  // Its history is gone after this, and nothing can bring it back.
  const stop = (name) =>
    sure(
      `Stop watching ${name}?`,
      'Its history goes too, and that cannot be undone. Nothing changes in Docker.',
      'Stop watching',
    );
  const watched = () => data.list.filter((c) => c.thing).map((c) => c.name);

  // The first time you choose, then press one button.
  const choose = () => {
    chosen ??= new Set(data.list.filter((c) => c.runs).map((c) => c.name));
    const add = h('button', { class: 'button main', type: 'button' });
    const count = () => {
      add.disabled = !chosen.size;
      add.textContent = chosen.size ? 'Watch ' + chosen.size : 'Nothing chosen';
    };
    count();
    add.addEventListener('click', async () => {
      add.disabled = true;
      wrong.textContent = '';
      try {
        await ask('POST', 'containers', { names: [...chosen], new: true });
        await app.refresh();
        app.finished('/');
      } catch (e) {
        wrong.textContent = e.message;
        count();
      }
    });
    return [
      h(
        'div',
        { class: 'card rows' },
        data.list.map((c) =>
          h(
            'label',
            { class: 'found' },
            h('input', {
              type: 'checkbox',
              class: 'tick',
              checked: chosen.has(c.name),
              onchange: (e) => {
                if (e.target.checked) chosen.add(c.name);
                else chosen.delete(c.name);
                count();
              },
            }),
            h('span', {}, c.name, !c.runs && h('small', {}, 'Off now')),
          ),
        ),
      ),
      h('div', { class: 'gap' }, add),
    ];
  };

  const manage = () => [
    h(
      'div',
      { class: 'card rows' },
      data.list.map((c) => {
        const t = app.state.things.find((x) => x.id === c.thing);
        const [word, tone] = t ? statusOf(t) : [c.runs ? 'Running, not watched' : 'Off now', 'soft'];
        return h(
          'div',
          { class: 'choice' },
          h(
            'span',
            { class: 'words' },
            t ? h('a', { class: 'strong', href: '/thing/' + t.id }, t.name) : h('span', { class: 'strong' }, c.name),
            h('small', { class: tone.replace('fine', '') }, word),
          ),
          toggle('Watch ' + c.name, !!c.thing, async (v) => {
            const name = t?.name ?? c.name;
            if (!v && !(await stop(name))) return false;
            const names = v ? [...watched(), c.name] : watched().filter((n) => n !== c.name);
            return send({ names }, `${name} is ${v ? 'watched now' : 'not watched any more'}`);
          }),
        );
      }),
    ),
    h(
      'div',
      { class: 'card gap rows' },
      choice({
        name: 'New ones too',
        help: 'When you install another app, it is watched by itself',
        field: toggle('New ones too', app.state.settings.docker.new, (v) =>
          send({ names: watched(), new: v }, `New ones too: ${v ? 'on' : 'off'}`),
        ),
      }),
      h(
        'div',
        { class: 'choice' },
        h(
          'button',
          {
            class: 'link bad',
            type: 'button',
            onclick: async () => {
              const text = 'Their history goes too. Nothing changes in Docker.';
              if (await sure('Stop watching containers?', text, 'Stop watching'))
                send({ off: true }, 'Containers are not watched any more');
            },
          },
          'Stop watching containers',
        ),
      ),
    ),
    foundApps(),
  ];

  // After a restore, the ones that this server does not have yet.
  const waiting = () => {
    const list = awayOf(app.state);
    if (!list.length) return null;
    const forget = async (things) => {
      const title = things.length === 1 ? `Forget ${things[0].name}?` : `Forget these ${things.length}?`;
      if (!(await sure(title, `${things.length === 1 ? 'Its' : 'Their'} history goes too.`, 'Forget'))) return;
      await run(
        async () => {
          for (const t of things) await ask('DELETE', 'things/' + t.id);
        },
        `${things.map((t) => t.name).join(', ')}: forgotten`,
      );
    };
    return [
      h('h2', { class: 'section' }, 'Not here yet'),
      h('p', { class: 'soft intro' }, 'They are in your backup. When one starts on this server, it goes on by itself.'),
      h(
        'div',
        { class: 'card rows' },
        list.map((t) =>
          h(
            'div',
            { class: 'choice' },
            h(
              'span',
              { class: 'words' },
              h('span', { class: 'strong' }, t.name),
              h('small', {}, 'Its history is kept'),
            ),
            h(
              'button',
              { class: 'button', type: 'button', 'aria-label': 'Forget ' + t.name, onclick: () => forget([t]) },
              'Forget',
            ),
          ),
        ),
        list.length > 1 &&
          h(
            'div',
            { class: 'choice' },
            h('button', { class: 'link bad', type: 'button', onclick: () => forget(list) }, 'Forget all'),
          ),
      ),
    ];
  };

  // Right after the install, the apps are here too, because this is where "Change" goes.
  const foundApps = () => {
    if (!apps?.length) return null;
    return [
      h('h2', { class: 'section' }, 'Apps'),
      h(
        'div',
        { class: 'card rows' },
        apps.map((t) => {
          const now = app.state.things.find((x) => x.kind === t.kind && x.address === t.address);
          return choice({
            name: t.name,
            help: t.address,
            field: toggle('Watch ' + t.name, !!now, async (v) => {
              if (!v && !(await stop(t.name))) return false;
              return run(
                async () => {
                  const { name, kind, address, expect, runsOn } = t;
                  const place = app.state.things.some((x) => x.id === runsOn) ? runsOn : '';
                  if (v) await ask('POST', 'things', [{ name, kind, address, expect, runsOn: place }]);
                  else if (now) await ask('DELETE', 'things/' + now.id);
                },
                `${t.name} is ${v ? 'watched now' : 'not watched any more'}`,
              );
            }),
          });
        }),
      ),
    ];
  };

  const server = () =>
    data.here &&
    h(
      'div',
      { class: 'card notice' },
      h(
        'span',
        {},
        h('b', { class: 'strong' }, 'Watch the server too? '),
        h('span', { class: 'soft' }, `The CPU, memory and disk of ${data.host}.`),
      ),
      h(
        'button',
        {
          class: 'button',
          type: 'button',
          onclick: () => run(() => ask('POST', 'here'), `${data.host} is watched now`),
        },
        'Watch it',
      ),
    );

  const draw = (now) => {
    const s = app.state;
    const next = JSON.stringify([data, containersOf(s).map((t) => [t.id, t.name, statusOf(t)]), s.settings.docker]);
    if (!now && next === last) return;
    last = next;
    if (!data) {
      body.replaceChildren(h('p', { class: 'soft', role: 'status' }, 'Asking Docker what it has.'));
    } else if (!data.ready && !data.helper) {
      body.replaceChildren(
        h(
          'div',
          { class: 'card' },
          h('p', {}, 'To watch containers, install Porchlight again. Your settings and history stay.'),
          h(
            'p',
            { class: 'gap' },
            h(
              'a',
              { href: 'https://github.com/dhanmina/porchlight#install', target: '_blank', rel: 'noopener' },
              'How to install it',
            ),
          ),
        ),
      );
    } else if (!data.ready) {
      body.replaceChildren(h('p', { class: 'soft', role: 'status' }, 'Asking Docker what it has.'));
    } else if (!data.list.length && !awayOf(s).length) {
      body.replaceChildren(
        ...[
          h(
            'div',
            { class: 'card' },
            h('p', { class: 'strong' }, 'No containers here'),
            h('p', { class: 'soft' }, 'Porchlight looks only at the server where it runs.'),
          ),
          server(),
          foundApps(),
        ]
          .flat()
          .filter(Boolean),
      );
    } else {
      body.replaceChildren(
        ...[server(), on() ? (data.list.length ? manage() : null) : choose(), waiting()].flat(2).filter(Boolean),
      );
    }
  };

  const load = async () => {
    clearTimeout(timer);
    try {
      data = await ask('GET', 'containers');
      wrong.textContent = '';
    } catch (e) {
      wrong.textContent = e.message;
    }
    if (left) return;
    draw(false);
    timer = setTimeout(load, data?.ready ? 20000 : 1000);
  };

  const found = app.state.settings.found;
  if (found) {
    apps = app.state.things.filter((t) => t.added === found.at && !t.server && t.kind !== 'container');
    ask('POST', 'no', { found: true }).catch(() => {});
  }
  draw(true);
  const ready = load();
  return {
    title: 'Docker containers',
    name: first ? 'Add' : 'Containers',
    ready,
    fresh: () => draw(false),
    leave: () => {
      left = true;
      clearTimeout(timer);
    },
    el: h(
      'div',
      {},
      first ? backLink('/add', 'Add') : backLink('/', 'Overview'),
      h('h1', { class: 'under-back' }, 'Docker containers'),
      h('p', { class: 'soft intro' }, 'On the server where Porchlight runs. You hear about it when one stops.'),
      wrong,
      body,
    ),
  };
}

// One line on the Overview for all of them. A broken one has its own line below it.
export function containerRows(s, broken) {
  const list = containersOf(s).filter((t) => !t.hidden || isBroken(t));
  if (!list.length) return [];
  const bad = list.some(isBroken);
  const words = countWords(list);
  const sure = list.some((t) => !['away', 'unknown', 'new'].includes(t.status));
  return [
    h(
      'a',
      { class: 'row site', href: '/containers' },
      h('span', { class: 'strong whole' }, 'Containers'),
      h('span', { class: 'status ' + (bad ? 'warn' : sure ? 'good' : 'soft') }, words),
      h('span', { hidden: true }),
      h('span', { class: 'wide' }),
      chevron(),
    ),
    ...list.filter(isBroken).map(broken),
  ];
}
