// Rows with a name on the left and a choice on the right. Every change is saved right away.
import { h } from './ui.js';

export function saver(send) {
  const word = h('span', { class: 'saved', role: 'status' });
  let timer;
  const save = async (change, field) => {
    clearTimeout(timer);
    word.className = 'saved';
    try {
      await send(change);
      field?.classList.remove('wrong');
      word.textContent = 'Saved';
      timer = setTimeout(() => {
        word.textContent = '';
      }, 2500);
      return true;
    } catch (e) {
      field?.classList.add('wrong');
      word.className = 'saved bad';
      word.textContent = e.message;
      return false;
    }
  };
  const say = (text) => {
    clearTimeout(timer);
    word.className = 'saved';
    word.textContent = text;
    timer = setTimeout(() => {
      word.textContent = '';
    }, 4000);
  };
  return { word, save, say };
}

// Links that each open one command. Pressing another one closes the first,
// so there are never two commands and nobody runs the wrong one.
export function oneCommand(place) {
  let open = '';
  return (name, make) =>
    h(
      'button',
      {
        class: 'link',
        type: 'button',
        onclick: async () => {
          open = open === name ? '' : name;
          place.replaceChildren(...(open ? [await make()].flat().filter(Boolean) : []));
        },
      },
      name,
    );
}

// All choice boxes on a page are as wide as the widest one, so their sides line up.
export function sameWidth(el) {
  requestAnimationFrame(() => {
    const boxes = [...el.querySelectorAll('select.field')];
    if (boxes.length < 2) return;
    const widest = Math.max(...boxes.map((b) => b.offsetWidth));
    for (const b of boxes) b.style.width = widest + 'px';
  });
}

const words = (name, help) =>
  h('span', { class: 'words' }, h('span', { class: 'strong' }, name), help && h('small', {}, help));

export function choice({ name, help, field, note, back, reset }) {
  return h(
    'div',
    { class: 'choice' },
    words(name, help),
    field,
    note &&
      h(
        'div',
        { class: 'under' },
        h('span', { class: 'warn strong' }, note),
        h('button', { class: 'link', type: 'button', onclick: reset }, back),
      ),
  );
}

export const tall = ({ name, help, field }) => h('label', { class: 'choice tall' }, words(name, help), field);

// One line: the name on the left and a wide box on the right.
export const line = ({ name, help, field }) => h('label', { class: 'choice line' }, words(name, help), field);

export function select(label, options, value, change) {
  const known = options.some(([v]) => String(v) === String(value));
  return h(
    'select',
    {
      class: 'field',
      'aria-label': label,
      value: String(value),
      onchange: (e) => change(options.find(([v]) => String(v) === e.target.value)?.[0] ?? value, e.target),
    },
    (known ? options : [[value, String(value)], ...options]).map(([v, text]) =>
      h('option', { value: String(v) }, text),
    ),
  );
}

export const toggle = (label, value, change) =>
  h('input', {
    type: 'checkbox',
    class: 'switch',
    role: 'switch',
    'aria-label': label,
    checked: value,
    onchange: (e) => change(e.target.checked, e.target),
  });

export function number(label, value, unit, change, most = 100) {
  const field = h('input', {
    type: 'number',
    class: 'field',
    'aria-label': label,
    min: 1,
    max: most,
    step: 1,
    value,
    inputmode: 'numeric',
    onchange: () => change(Math.round(Number(field.value)), field),
  });
  return h('span', { class: 'unit' }, field, h('span', {}, unit));
}

export const AFTER = [
  [20, '20 seconds'],
  [60, '1 minute'],
  [120, '2 minutes'],
  [300, '5 minutes'],
  [600, '10 minutes'],
  [1800, '30 minutes'],
];
export const wordFor = (options, value) => options.find(([v]) => v === value)?.[1] ?? String(value);
