// Rows with a name on the left and a choice on the right. Every change is saved right away.
import { h, icon, isPhone } from './ui.js';
import { notSaved, short, tell } from './toast.js';

// What stands in a box, in words.
function wordsOf(field) {
  if (field.type === 'checkbox') return field.checked ? 'on' : 'off';
  if (field.matches('select')) return field.selectedOptions[0]?.textContent ?? '';
  const unit = field.closest('.unit')?.lastChild.textContent ?? '';
  return field.value.trim() + (unit && unit !== '%' ? ' ' : '') + unit;
}
const nameOf = (field) =>
  field.dataset.name ||
  field.closest('.choice')?.querySelector('.strong')?.textContent ||
  field.getAttribute('aria-label') ||
  '';

// Every box remembers what was in it before somebody touched it.
for (const event of ['pointerdown', 'focusin', 'keydown']) {
  addEventListener(
    event,
    (e) => {
      const field = e.target;
      if (field instanceof HTMLElement && field.matches('input, select, textarea') && field.dataset.was === undefined) {
        field.dataset.was = wordsOf(field);
      }
    },
    true,
  );
}

const isObject = (x) => x && typeof x === 'object' && !Array.isArray(x);
// The part of old that this change writes over, so it can go back. What was not there is empty.
const partOf = (old, change) =>
  Object.fromEntries(
    Object.entries(change).map(([key, v]) => {
      const was = old?.[key];
      if (isObject(v)) return [key, partOf(was, v)];
      return [key, was ?? (typeof v === 'string' ? '' : typeof v === 'boolean' ? false : null)];
    }),
  );
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

/**
 * Saves a change, and a card says what is different now, or why it did not work. from gives
 * what is changed, as Porchlight knows it, so the card can take it back.
 * @param {any} app
 * @param {(change: any) => Promise<any>} send
 * @param {() => any} from
 * @param {string} [of] the name of the thing, when it is about one thing
 */
export function saver(app, send, from, of = '') {
  /** @param {any} change @param {any} [field] @param {{title: string, text?: string, back?: string}} [words] */
  return async (change, field, words) => {
    const start = of ? short(of, 30) + ': ' : '';
    const name = field ? nameOf(field) : '';
    const now = field ? wordsOf(field) : '';
    const was = field?.dataset.was;
    const line = (value) =>
      start + (start && name ? name[0].toLowerCase() + name.slice(1) : name) + ': ' + short(value || 'empty');
    const before = partOf(from(), change);
    try {
      await send(change);
      const after = partOf(from(), change);
      field?.classList.remove('wrong');
      if (field) field.dataset.was = now;
      if (same(before, after)) return true;
      const old = was ?? (now === 'on' ? 'off' : 'on');
      tell({
        key: of + JSON.stringify(change, (_, v) => (isObject(v) ? v : null)) + name,
        title: words?.title ?? line(now),
        text: (first) =>
          words
            ? words.text
            : field && first.words !== now && field.type !== 'checkbox'
              ? 'Before: ' + short(first.words || 'empty')
              : '',
        was: { value: before, words: old },
        now: { value: after, words: now },
        undo: async (first) => {
          await app.refresh();
          if (!same(partOf(from(), change), after)) throw new Error('It was changed on another device since then.');
          await send(first.value);
          app.redraw();
          return words ? words.back : line(first.words);
        },
      });
      return true;
    } catch (e) {
      field?.classList.add('wrong');
      notSaved(
        e.message,
        (words ? 'It' : short(start + (start && name ? name[0].toLowerCase() + name.slice(1) : name)) || 'It') +
          ' was not saved',
      );
      return false;
    }
  };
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

// The small cards are in the lower right corner. What scrolls there gets space at its end, so
// a card never covers the last row.
export function roomForCards(el) {
  el.classList.remove('has-room');
  el.classList.toggle('has-room', !isPhone() && el.scrollHeight > el.clientHeight + 2);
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

/** @returns {any} */
const words = (name, help) =>
  h('span', { class: 'words' }, h('span', { class: 'strong' }, name), help && h('small', {}, help));

// normal says what the number is for most people. It only shows next to another number.
// over says that something is above the number already.
/** @param {{name: any, help?: any, field?: any, normal?: any, over?: any}} row */
export function choice({ name, help, field, normal, over }) {
  const more = normal ? [help, `Normal is ${normal}`].filter(Boolean).join('. ') : help;
  const says = words(name, more);
  if (over) says.append(h('small', { class: 'bad' }, over));
  return h('div', { class: 'choice' }, says, field);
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
      'data-was': options.find(([v]) => String(v) === String(value))?.[1] ?? String(value),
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

export function number(label, value, unit, change, [least, most]) {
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
    'data-was': value + (unit === '%' ? '' : ' ') + unit,
    min: least,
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
  // Somebody types a number and closes the page right away.
  const leave = () => (field.isConnected ? save() : removeEventListener('pagehide', leave));
  addEventListener('pagehide', leave);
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
  /** @param {any} [words] a title, or a whole card */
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
      if (words) tell(typeof words === 'string' ? { title: words } : words);
    });
  }
  after = null;
  return { el, list, open, back, isOpen };
}
