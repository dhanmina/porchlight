// The cards that say if something that you just did worked. On a computer they are in the lower
// right corner, on a phone at the top, because the keyboard covers the rest. What happens by
// itself, like a server that goes down, never shows here, because it must stay.
import { h, icon, isPhone } from './ui.js';

/**
 * title is what changed, by its name. A new card with the same key takes the place of the old one.
 * @typedef {{title: any, text?: any, undo?: () => Promise<any>, action?: [string, () => void], bad?: boolean, key?: string}} Card
 */

const place = h('div', { class: 'toasts' });
let cards = []; // the oldest first
let held = false; // a mouse is on them, so nothing moves

const most = () => (isPhone() ? 1 : 3);

function drop(card) {
  clearTimeout(card.timer);
  cards = cards.filter((x) => x !== card);
  card.el.remove();
}

function wait(card) {
  clearTimeout(card.timer);
  if (!held) card.timer = setTimeout(() => drop(card), card.bad ? 10_000 : card.undo || card.action ? 7000 : 4000);
}

function hold(yes) {
  held = yes;
  for (const card of cards) {
    if (yes) clearTimeout(card.timer);
    else wait(card);
  }
}
place.addEventListener('pointerenter', (e) => e.pointerType === 'mouse' && hold(true));
place.addEventListener('pointerleave', () => hold(false));

// A bad one is never pushed out by a good one.
function makeSpace() {
  const good = cards.filter((x) => !x.bad);
  const bad = cards.filter((x) => x.bad);
  const goods = isPhone() && bad.length ? 1 : Math.max(0, most() - bad.length);
  for (const card of good.slice(0, Math.max(0, good.length - goods))) drop(card);
  if (bad.length <= most()) return;
  // Many that did not work are one card.
  const { reasons } = bad.reduce((all, x) => ({ reasons: all.reasons.add(x.text) }), { reasons: new Set() });
  const count = bad.reduce((n, x) => n + (x.count || 1), 0);
  for (const card of bad) drop(card);
  add({
    title: `${count} things did not work`,
    text: reasons.size === 1 ? [...reasons][0] : 'Try them again.',
    bad: true,
    count,
  });
}

/** @param {Card & {count?: number}} what */
function add(what) {
  if (!place.isConnected) document.body.append(place);
  const { title, text, undo, action, bad = false, key = '', count = 1 } = what;
  const old = key && cards.find((x) => x.key === key);
  const card = { title, text, undo, bad, action, key, count, timer: 0, el: null };
  const press = async (work) => {
    drop(card);
    await work();
  };
  const back = async () => {
    try {
      const words = await undo();
      add({ title: words || 'Undone', text: words ? 'Like before' : '', key });
    } catch (e) {
      add({ title: 'That could not be undone', text: e.message, bad: true });
    }
  };
  card.el = h(
    'div',
    {
      class: 'toast' + (bad ? ' bad' : ''),
      role: bad ? 'alert' : 'status',
      onclick: (e) => e.target.closest('button') || drop(card),
    },
    icon(bad ? 'close' : 'check', 22),
    h('span', {}, h('b', {}, title), text && h('small', {}, text)),
    undo && h('button', { class: 'link', type: 'button', onclick: () => press(back) }, 'Undo'),
    action && h('button', { class: 'link', type: 'button', onclick: () => press(action[1]) }, action[0]),
  );
  if (old) {
    clearTimeout(old.timer);
    old.el.replaceWith(card.el);
    card.el.classList.add('again');
    cards = cards.map((x) => (x === old ? card : x));
  } else {
    place.append(card.el);
    cards.push(card);
    makeSpace();
  }
  wait(card);
}

/** @param {Card} what */
export const tell = (what) => add(what);

// Why something did not work.
/**
 * @param {string} text
 * @param {string} [title]
 */
export const notSaved = (text, title = 'That did not work') => add({ title, text, bad: true, key: 'bad ' + title });

// When Porchlight answers again, nobody has to read that it does not.
export function answers() {
  for (const card of cards.filter((x) => x.bad && String(x.text).startsWith('Porchlight does not answer'))) drop(card);
}

// A long name or note must not make a big card.
export const short = (words, most = 60) => {
  const letters = [...String(words)];
  return letters.length > most
    ? letters
        .slice(0, most - 1)
        .join('')
        .trimEnd() + '…'
    : letters.join('');
};
