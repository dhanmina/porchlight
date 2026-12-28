// Rows with a name on the left and a choice on the right. Every change is saved right away.
import { h, icon } from './ui.js';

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

// normal says what the number is for most people. It only shows next to another number.
/** @param {{name: any, help?: any, field?: any, normal?: any}} row */
export function choice({ name, help, field, normal }) {
  const more = normal ? [help, `Normal is ${normal}`].filter(Boolean).join('. ') : help;
  return h('div', { class: 'choice' }, words(name, more), field);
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
      onchange: async (e) => {
        const field = e.target;
        const ok = await change(options.find(([v]) => String(v) === field.value)?.[0] ?? value, field);
        if (ok === false) field.value = String(value);
        else value = field.value;
      },
    },
    (known ? options : [[value, String(value)], ...options]).map(([v, text]) =>
      h('option', { value: String(v) }, text),
    ),
  );
}

// A switch that could not be saved goes back, so it never shows something that is not true.
export const toggle = (label, value, change) => {
  const flip = async (e) => {
    const field = e.target;
    let ok = false;
    try {
      ok = (await change(field.checked, field)) !== false;
    } finally {
      if (!ok) field.checked = !field.checked;
    }
  };
  return h('input', {
    type: 'checkbox',
    class: 'switch',
    role: 'switch',
    'aria-label': label,
    checked: value,
    onchange: flip,
  });
};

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

// One thing at a time: what opens takes the place of the list, with its own title and a way back.
// It is a step in the browser's history, so swiping back on a phone goes to the list too.
let after = null; // what to say in the list when it is here again
export function oneAtATime(backTo) {
  const list = h('div');
  const inside = h('div', { class: 'inside', tabindex: '-1', hidden: true });
  const el = h('div', { class: 'one' }, list, inside);
  const isOpen = () => !inside.hidden;
  let row = -1;
  const buttons = () => [...list.querySelectorAll('.choice .button')];
  const back = (words = '') => {
    if (!isOpen()) return;
    after = { backTo, row, words };
    history.back(); // the page draws itself again, with the list
  };
  const open = (title, help, make, button) => {
    if (button) row = buttons().indexOf(button);
    if (!isOpen()) {
      const now = history.state || {};
      history.pushState({ ...now, n: (now.n || 0) + 1, inside: true }, '');
    }
    list.hidden = true;
    inside.hidden = false;
    inside.replaceChildren(
      h('button', { class: 'back', type: 'button', onclick: () => back() }, icon('back', 20), backTo),
      h('h2', {}, title),
      help && h('p', { class: 'soft' }, help),
      ...[make()].flat().filter(Boolean),
    );
    el.closest('.card')?.scrollTo(0, 0);
    if (el.getBoundingClientRect().top < 0) scrollTo(0, 0);
    // Without a box to type in, the keys still have to arrive here.
    const box = inside.querySelector('form input:not([type=checkbox], [type=file], [hidden])');
    (box || inside).focus({ preventScroll: true });
  };
  inside.addEventListener('keydown', (e) => e.key === 'Escape' && back());
  if (after?.backTo === backTo) {
    const { words, row: last } = after;
    requestAnimationFrame(() => {
      const button = buttons()[last];
      button?.focus({ preventScroll: true });
      if (words)
        (button?.closest('.choice') || list.lastChild).after(h('p', { class: 'right-text', role: 'status' }, words));
    });
  }
  after = null;
  return { el, list, open, back, isOpen };
}
