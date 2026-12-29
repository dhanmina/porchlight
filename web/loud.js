// Quiet hours: the list of what still makes a sound at night.
import { counted, h, icon } from './ui.js';

const KINDS = { all: 'All', servers: 'Servers', apps: 'Apps', chosen: 'Chosen' };
const FEW = 5;

// What stands beside "These still make a sound".
export function loudWords(app) {
  const { things, settings } = app.state;
  const names = things.filter((t) => settings.quiet.loud.includes(t.id)).map((t) => t.name);
  if (!names.length) return 'Nothing. All messages come without a sound.';
  if (names.length === things.length) return 'Everything. So your quiet hours change nothing.';
  const more = names.length - FEW;
  if (more > 0) return `${names.slice(0, FEW).join(', ')} and ${more} more`;
  return names.length > 1 ? names.slice(0, -1).join(', ') + ' and ' + names.at(-1) : names[0];
}

export function loudList(app, save) {
  let kind = 'all';
  let text = '';
  const loud = () => app.state.settings.quiet.loud;
  // What you just turned off stays in "Chosen" until you look again, so nothing jumps.
  let chosen = [];
  const seen = () =>
    app.state.things.filter(
      (t) =>
        t.name.toLowerCase().includes(text.toLowerCase()) &&
        { all: true, servers: t.server, apps: !t.server, chosen: chosen.includes(t.id) }[kind],
    );
  const list = h('div', { class: 'loud-list' });
  const count = h('p', { class: 'small soft', role: 'status' });
  const send = async (next, title) => {
    const ids = app.state.things.map((t) => t.id).filter((id) => next.includes(id)); // always in one order
    const ok = await save({ quiet: { loud: ids } }, null, { title, back: 'The list is like before' });
    mark();
    return ok;
  };
  const row = (t) =>
    h(
      'label',
      { class: 'found' },
      h('span', {}, t.name),
      h('input', {
        type: 'checkbox',
        class: 'switch',
        role: 'switch',
        'aria-label': `${t.name} makes a sound at night`,
        'data-id': t.id,
        onchange: (e) => {
          const on = e.target.checked;
          const rest = loud().filter((id) => id !== t.id);
          send(on ? [...rest, t.id] : rest, `${t.name} ${on ? 'can make a' : 'makes no'} sound at night`);
        },
      }),
    );
  const all = h('button', { class: 'link', type: 'button' }, 'Choose all');
  const none = h('button', { class: 'link', type: 'button' }, 'Choose none');
  // Only the switches change, so the list stays where it is.
  const mark = () => {
    const now = loud();
    for (const field of list.querySelectorAll('.switch')) field.checked = now.includes(field.dataset.id);
    count.textContent = `${now.length ? counted(now.length, 'makes', 'make') : 'Nothing makes'} a sound at night`;
    const ids = seen().map((t) => t.id);
    all.disabled = ids.every((id) => now.includes(id));
    none.disabled = !ids.some((id) => now.includes(id));
  };
  const draw = () => {
    const things = seen();
    list.replaceChildren(
      ...(things.length
        ? things.map(row)
        : [h('p', { class: 'soft empty-line' }, text ? `Nothing is called "${text}".` : 'Nothing is chosen.')]),
    );
    mark();
  };
  all.addEventListener('click', () => {
    const ids = seen().map((t) => t.id);
    send([...loud(), ...ids], `${counted(ids.length, 'can', 'can')} make a sound at night`);
  });
  none.addEventListener('click', () => {
    const ids = seen().map((t) => t.id);
    send(
      loud().filter((id) => !ids.includes(id)),
      `${counted(ids.length, 'makes', 'make')} no sound at night`,
    );
  });
  const chips = Object.entries(KINDS).map(([id, name]) =>
    h(
      'button',
      {
        class: 'chip',
        type: 'button',
        'aria-pressed': String(id === kind),
        onclick: (e) => {
          kind = id;
          chosen = loud();
          for (const chip of chips) chip.setAttribute('aria-pressed', String(chip === e.currentTarget));
          draw();
        },
      },
      name,
    ),
  );
  const field = h('input', {
    class: 'field',
    type: 'search',
    'aria-label': 'Search by name',
    placeholder: 'Search',
    oninput: () => {
      text = field.value.trim();
      draw();
    },
  });
  const undone = () => (list.isConnected ? mark() : removeEventListener('undone', undone));
  addEventListener('undone', undone);
  draw();
  return [
    h('div', { class: 'filter' }, chips, h('label', { class: 'search' }, icon('search', 20), field)),
    h('div', { class: 'loud-top' }, count, h('span', { class: 'links' }, all, none)),
    list,
  ];
}
