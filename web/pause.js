// The button that stops the messages for a while.
import { ask, clock, h, hourName, icon, menuButton } from './ui.js';
import { tell } from './toast.js';

// "Pause" with its little list. thing is an ID, or '' for everything.
// name is what the card says. A pause without an end is a very big number.
export function pauseButton(thing, until, changed, name) {
  const now = Date.now() / 1000;
  const FOREVER = 1e12;
  const send = (t) => ask('POST', 'pause', { thing, until: t >= FOREVER ? -1 : Math.round(t) });
  const wordsFor = (t) =>
    t >= 0 && t < now
      ? `${name} is not paused any more`
      : `${name} is paused until ` + (t < 0 || t >= FOREVER ? 'you turn it on' : clock(t));
  const set = async (t) => {
    await send(t);
    tell({
      key: 'pause ' + thing,
      title: wordsFor(t),
      text: t === 0 ? '' : 'You get no messages about it',
      was: until > now ? until : 0,
      now: t < 0 ? 2 ** 40 : t,
      undo: async (first) => {
        await send(first);
        await changed();
        return wordsFor(first);
      },
    });
    changed();
  };
  if (until > now) {
    return h('button', { class: 'button with-icon', onclick: () => set(0) }, icon('play', 20), 'Turn it on');
  }
  const morning = new Date();
  if (morning.getHours() >= 8) morning.setDate(morning.getDate() + 1);
  morning.setHours(8, 0, 0, 0);
  return menuButton(
    [icon('pause', 20), 'Pause'],
    [
      ['1 hour', () => set(now + 3600)],
      ['4 hours', () => set(now + 4 * 3600)],
      ['Until ' + hourName(8), () => set(morning.getTime() / 1000)],
      ['Until I turn it on', () => set(-1)],
    ],
    'with-icon',
  );
}
