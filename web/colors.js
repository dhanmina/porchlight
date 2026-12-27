// The colors of the lines, and the picker for them.
import { h } from './ui.js';

// These have one version for light and one for dark, in style.css.
export const READY = {
  c1: 'Blue',
  c2: 'Orange',
  c3: 'Green',
  c4: 'Purple',
  c5: 'Pink',
  c6: 'Gold',
  c7: 'Teal',
  c8: 'Gray',
};
// Blue, orange and gray are easy to tell apart, also for color blind people.
const ORDER = ['c1', 'c2', 'c8', 'c4', 'c7', 'c5', 'c3', 'c6'];
export const nextColor = (main, taken) => [main, ...ORDER].find((c) => !taken.includes(c)) ?? main;

const parts = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
const light = (rgb) => {
  const [r, g, b] = rgb.map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
};
const contrast = (a, b) => (Math.max(light(a), light(b)) + 0.05) / (Math.min(light(a), light(b)) + 0.05);
const variable = (name) => {
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v.length === 4 ? '#' + [...v.slice(1)].map((x) => x + x).join('') : v;
};

// Someone's own color gets darker or lighter until you can see it on the card.
function visible(hex) {
  const card = parts(variable('--card'));
  const to = light(card) > 0.5 ? 0 : 255;
  let rgb = parts(hex);
  for (let i = 0; i < 20 && contrast(rgb, card) < 3; i++) rgb = rgb.map((v) => Math.round(v + (to - v) * 0.1));
  return '#' + rgb.map((v) => v.toString(16).padStart(2, '0')).join('');
}
const isOwn = (color) => color.startsWith('#');
export const paintOf = (color) => (isOwn(color) ? visible(color) : `var(--${color})`);
const hexOf = (color) => (isOwn(color) ? visible(color) : variable('--' + color));

function isRed(hex) {
  const [r, g, b] = parts(hex);
  const most = Math.max(r, g, b);
  const spread = most - Math.min(r, g, b);
  if (most !== r || spread < 90) return false;
  return Math.abs(((g - b) / spread) * 60) < 14;
}

// A word about a color that is hard to use. It never stops anyone.
export function colorHint(color, others = []) {
  const mine = parts(hexOf(color));
  const same = others.find((o) => Math.hypot(...parts(hexOf(o.color)).map((v, i) => v - mine[i])) < 45);
  if (same) return `Looks almost the same as ${same.name}.`;
  return isOwn(color) && isRed(color) ? 'Red also means a problem in Porchlight.' : '';
}

// Eight ready colors, and "Your own" with the picker of the device. It is never drawn again
// while you pick, because that would close the picker.
export function picker(name, color, pick) {
  const own = h('input', {
    type: 'color',
    'aria-label': 'Your own color for ' + name,
    value: hexOf(color),
    oninput: () => choose(own.value),
  });
  const buttons = Object.entries(READY).map(([key, word]) =>
    h('button', {
      type: 'button',
      class: 'dot',
      title: word,
      'aria-label': word,
      'data-color': key,
      style: `--mine: var(--${key})`,
      onclick: () => choose(key),
    }),
  );
  const mark = (now) => {
    for (const b of buttons) b.setAttribute('aria-pressed', String(b.dataset.color === now));
    own.parentElement?.classList.toggle('on', isOwn(now));
  };
  const choose = (next) => {
    mark(next);
    if (!isOwn(next)) own.value = hexOf(next);
    pick(next);
  };
  const el = h(
    'div',
    { class: 'picker', role: 'group', 'aria-label': 'Color of ' + name },
    buttons,
    h('label', { class: 'own' }, own, 'Your own'),
  );
  mark(color);
  return el;
}
