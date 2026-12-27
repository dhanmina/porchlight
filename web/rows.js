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

// Buttons that open something in one place. The open one becomes "Close", so there is always a
// way back. Pressing another one closes the first, so there are never two commands.
export function openers(place, word = 'Close', kind = 'link') {
  let open = null;
  const close = (instead) => {
    place.replaceChildren(...(instead ? [instead] : []));
    if (!open) return;
    open.button.textContent = open.name;
    open.button.setAttribute('aria-expanded', 'false');
    open = null;
  };
  const leave = (e) => {
    if (e.key !== 'Escape' || !open) return;
    const { button } = open;
    close();
    button.focus();
  };
  place.addEventListener('keydown', leave);
  const opener = (name, make, whenOpen = word) => {
    const press = async () => {
      if (open?.button === button) return close();
      close();
      button.style.minWidth = button.getBoundingClientRect().width + 'px'; // the others must not move
      button.textContent = whenOpen;
      button.setAttribute('aria-expanded', 'true');
      open = { button, name };
      let what;
      try {
        what = await make();
      } catch (e) {
        what = h('p', { class: 'wrong-text', role: 'alert' }, e.message);
      }
      if (open?.button !== button) return;
      place.replaceChildren(...[what].flat().filter(Boolean));
      place.querySelector(':scope > form input')?.focus();
    };
    const button = h(
      'button',
      { class: kind, type: 'button', 'aria-expanded': 'false', onclick: press, onkeydown: leave },
      name,
    );
    return button;
  };
  return { opener, close };
}

// All choice boxes on a page are as wide as the widest one, so their sides line up.
export function sameWidth(el) {
  // Before the font is here, every box is measured too wide.
  document.fonts.ready.then(() => {
    const boxes = [...el.querySelectorAll('select.field')];
    if (boxes.length < 2) return;
    const widest = Math.max(...boxes.map((b) => b.offsetWidth));
    for (const b of boxes) b.style.width = widest + 'px';
  });
}

const words = (name, help) =>
  h('span', { class: 'words' }, h('span', { class: 'strong' }, name), help && h('small', {}, help));

/** @param {{name: any, help?: any, field?: any, note?: any, back?: any, reset?: any}} row */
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
/** @param {{name: any, help?: any, field: any}} row */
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
  // Every press of an arrow is a change. Saving draws the box again, so it waits for the last one.
  let timer = 0;
  const save = () => {
    if (!timer) return;
    clearTimeout(timer);
    timer = 0;
    change(Math.round(Number(field.value)), field);
  };
  const field = h('input', {
    type: 'number',
    class: 'field',
    'aria-label': label,
    min: 1,
    max: most,
    step: 1,
    value,
    inputmode: 'numeric',
    onchange: () => {
      clearTimeout(timer);
      timer = setTimeout(save, 800);
    },
    onblur: save,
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
