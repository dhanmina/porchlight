// The cards that say if something that you just did worked. On a computer they are in the lower
// right corner, on a phone at the top, because the keyboard covers the rest. What happens by
// itself, like a server that goes down, never shows here, because it must stay.
import { h, icon, isPhone } from './ui.js';

/**
 * title is what changed, by its name. A new card with the same key takes the place of the old one.
 * was and now are what it was before and is now. When the old card is still there, its "was" counts,
 * so Undo goes back to the value before the first change.
 * @typedef {{title: any, text?: any, undo?: (first?: any) => Promise<any>, action?: [string, () => void], bad?: boolean, key?: string, was?: any, now?: any}} Card
 */

const place = h('div', { class: 'toasts' });
let cards = []; // the oldest first
let held = false; // a mouse is on them, so nothing moves
let leaving = []; // fading, and the mouse can still bring them back

const most = () => (isPhone() ? 1 : 3);

const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
const FAR = () => (isPhone() ? -8 : 8); // it sinks to where it came from

function remove(card) {
  // The others glide to their new place.
  const others = [...place.children].filter((el) => el !== card.el);
  const tops = others.map((el) => el.getBoundingClientRect().top);
  card.el.remove();
  if (calm()) return;
  others.forEach((el, i) => {
    const far = tops[i] - el.getBoundingClientRect().top;
    if (Math.abs(far) > 1) {
      el.animate([{ transform: `translateY(${far}px)` }, { transform: 'none' }], { duration: 200, easing: 'ease-out' });
    }
  });
}

// quick is for a press. A card that goes by itself comes back when the mouse is on it.
function drop(card, quick = false, to = `translateY(${FAR()}px)`) {
  clearTimeout(card.timer);
  cards = cards.filter((x) => x !== card);
  if (!card.el.isConnected) return;
  if (calm()) return remove(card);
  card.el.inert = quick;
  const end = { opacity: 0, transform: to };
  card.leaves = card.el.animate([{ opacity: 1, transform: card.el.style.transform || 'none' }, end], {
    duration: quick ? 150 : 300,
    easing: 'ease-in',
    fill: 'forwards',
  });
  card.leaves.onfinish = () => remove(card);
  if (!quick) leaving.push(card);
}

function comeBack(card) {
  leaving = leaving.filter((x) => x !== card);
  if (card.leaves?.playState !== 'running' || (card.key && cards.some((x) => x.key === card.key))) return;
  card.leaves.onfinish = null;
  card.leaves.cancel();
  const order = [...place.children];
  cards = [...cards, card].toSorted((a, b) => order.indexOf(a.el) - order.indexOf(b.el));
}

function wait(card) {
  clearTimeout(card.timer);
  if (!held) card.timer = setTimeout(() => drop(card), card.bad ? 10_000 : card.undo || card.action ? 7000 : 4000);
}

function hold(yes) {
  held = yes;
  if (yes) for (const card of leaving) comeBack(card);
  leaving = [];
  for (const card of cards) {
    if (yes) clearTimeout(card.timer);
    else wait(card);
  }
}
place.addEventListener('pointerenter', (e) => e.pointerType === 'mouse' && hold(true));
place.addEventListener('pointerleave', () => hold(false));

// A finger pushes a card away, up or sideways. A short move is still a tap.
const MOVES = 8;
const AWAY = 48;
function swipe(card) {
  const { el } = card;
  let from = null; // where the finger came down
  let side = ''; // it goes only one way, x or y
  let far = 0;
  const back = () => {
    from = null;
    if (!side) return;
    side = '';
    const was = el.style.transform;
    el.style.transform = '';
    if (!calm()) el.animate([{ transform: was }, { transform: 'none' }], { duration: 150, easing: 'ease-out' });
    wait(card);
  };
  el.addEventListener('pointerdown', (e) => {
    if (e.pointerType === 'mouse' || !e.isPrimary) return;
    from = { x: e.clientX, y: e.clientY };
    side = '';
    far = 0;
  });
  el.addEventListener('pointermove', (e) => {
    if (!from || !e.isPrimary) return;
    const x = e.clientX - from.x;
    const y = Math.min(0, e.clientY - from.y);
    if (!side) {
      if (Math.max(Math.abs(x), -y) < MOVES) return;
      side = Math.abs(x) > -y ? 'x' : 'y';
      el.setPointerCapture(e.pointerId);
      clearTimeout(card.timer);
    }
    far = side === 'x' ? x : y;
    el.style.transform = `translate${side.toUpperCase()}(${far}px)`;
  });
  el.addEventListener('pointerup', () => {
    if (!side || Math.abs(far) < AWAY) return back();
    from = null;
    drop(card, true, `translate${side.toUpperCase()}(${Math.sign(far) * (side === 'x' ? innerWidth : 160)}px)`);
  });
  el.addEventListener('pointercancel', back);
  // The finger let go on "Undo", but it was no press.
  el.addEventListener(
    'click',
    (e) => {
      if (!far) return;
      far = 0;
      e.stopPropagation();
      e.preventDefault();
    },
    true,
  );
}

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
  const { title, action, bad = false, key = '', count = 1 } = what;
  const old = key && cards.find((x) => x.key === key);
  const was = old && old.was !== undefined && what.was !== undefined ? old.was : what.was;
  // Back at the first value there is nothing to undo.
  const undo = was !== undefined && JSON.stringify(was) === JSON.stringify(what.now) ? undefined : what.undo;
  const text = typeof what.text === 'function' ? what.text(was) : what.text;
  const card = { title, text, undo, bad, action, key, count, was, timer: 0, el: null, leaves: null };
  const press = async (work) => {
    drop(card, true);
    await work();
  };
  const back = async () => {
    try {
      const words = await undo(was);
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
      onclick: (e) => e.target.closest('button') || drop(card, true),
    },
    icon(bad ? 'close' : 'check', 22),
    h('span', {}, h('b', {}, title), text && h('small', {}, text)),
    undo && h('button', { class: 'link', type: 'button', onclick: () => press(back) }, 'Undo'),
    action && h('button', { class: 'link', type: 'button', onclick: () => press(action[1]) }, action[0]),
  );
  swipe(card);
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
