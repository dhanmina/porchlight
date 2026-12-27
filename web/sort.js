import { h, icon, keepHere, kept } from './ui.js';

// Sorting. Each list has its own, and it stays on this device. Your own order is the normal one.
const WORST = ['down', 'trying', 'unknown', 'new', 'away', 'paused', 'off', 'working'];
const SORTS = {
  servers: {
    name: ['Name', (t) => t.name],
    status: ['Status', (t) => WORST.indexOf(t.status)],
    cpu: ['CPU', (t) => t.cpu],
    memory: ['Memory', (t) => t.memory],
    disk: ['Disk', (t) => t.shown.disk],
  },
  sites: {
    name: ['Name', (t) => t.name],
    status: ['Status', (t) => WORST.indexOf(t.status)],
    ms: ['Answers in', (t) => t.ms],
    downs: ['Problems', (t) => t.downFor],
  },
};
const sorts = { servers: ['', false], sites: ['', false] };
for (const list of Object.keys(SORTS)) {
  const choices = Object.keys(SORTS[list]).flatMap((k) => [k, k + ' back']);
  const [by, back] = kept('sort-' + list, choices, '').split(' ');
  sorts[list] = [by, !!back];
}
const lastOrder = {};
let pointing = 0; // when you last pointed at a list

export function sorted(list, things) {
  const [by, back] = sorts[list];
  if (!by) return things;
  const old = lastOrder[list];
  if (Date.now() - pointing < 5000 && old && things.every((t) => old.includes(t.id))) {
    return things.toSorted((a, b) => old.indexOf(a.id) - old.indexOf(b.id));
  }
  const value = SORTS[list][by][1];
  const up = by === 'name' || by === 'status'; // numbers start with the highest
  const next = things.toSorted((a, b) => {
    let x = value(a),
      y = value(b);
    if (x === null || y === null) return Number(x === null) - Number(y === null); // no number goes last
    if (typeof x === 'string') return x.localeCompare(y, undefined, { numeric: true }) * (back ? -1 : 1);
    [x, y] = [Math.round(x), Math.round(y)];
    return (x - y) * (up === back ? -1 : 1);
  });
  lastOrder[list] = next.map((t) => t.id);
  return next;
}

function sortBy(list, by, back, again) {
  sorts[list] = [by, back];
  keepHere('sort-' + list, by && by + (back ? ' back' : ''));
  pointing = 0;
  again();
}

// The titles above a list. Press one to sort: once, the other way around, and back to your own order.
export function titles(list, again) {
  const [by, back] = sorts[list];
  return h(
    'div',
    { class: 'row names' + (list === 'sites' ? ' site' : '') },
    Object.entries(SORTS[list]).map(([key, [name]]) =>
      h(
        'span',
        {},
        h(
          'button',
          {
            type: 'button',
            'aria-pressed': String(by === key),
            'data-sort': key,
            title: by !== key ? 'Sort by ' + name : back ? 'Back to your own order' : 'Sort the other way around',
            onclick: (e) => {
              const byKey = e.detail === 0;
              if (by !== key) sortBy(list, key, false, again);
              else sortBy(list, back ? '' : key, !back, again);
              if (byKey) {
                /** @type {HTMLElement} */
                const title = document.querySelector(`.${list} [data-sort=${key}]`);
                title?.focus({ preventScroll: true });
              }
            },
          },
          name,
          by === key &&
            h('i', { class: 'arrow' + (back === (key === 'name' || key === 'status') ? '' : ' up') }, icon('next', 14)),
        ),
      ),
    ),
  );
}

// On a phone there are no titles, so the same choice is a list beside the heading.
export function heading(list, name, count, first, again) {
  const [by, back] = sorts[list];
  return h(
    'div',
    { class: 'section with-sort' + (first ? ' first' : '') },
    h('h2', {}, name),
    count > 1 &&
      h(
        'label',
        { class: 'sort' },
        icon('sort', 18),
        h('span', {}, by ? SORTS[list][by][0] : 'Sort'),
        h(
          'select',
          {
            'aria-label': 'Sort ' + name,
            value: by + (back ? ' back' : ''),
            onchange: (e) => {
              const [next, turn] = e.target.value.split(' ');
              sortBy(list, next, !!turn, again);
            },
          },
          h('option', { value: '' }, 'Your own order'),
          Object.entries(SORTS[list]).flatMap(([key, [title]]) => {
            const two = { name: ['A to Z', 'Z to A'], status: ['down first', 'working first'] }[key] || [
              'highest first',
              'lowest first',
            ];
            return two.map((w, i) => h('option', { value: key + (i ? ' back' : '') }, `${title}, ${w}`));
          }),
        ),
      ),
  );
}

// While you point at a list, its rows stay where they are.
export function pointed(e) {
  pointing = e.type === 'pointerleave' && e.pointerType === 'mouse' ? 0 : Date.now();
}
