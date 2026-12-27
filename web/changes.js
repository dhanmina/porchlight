// Says in a few words what a line did, like "Fell from 38% to 17% at 3:50 AM".
import { clock, moment, say } from './ui.js';
import { secondsAt } from './chart.js';

// How big a change must be before it gets words.
const JUMP = { cpu: () => 15, heat: () => 8, time: (before) => Math.max(100, before) };
const PEAK = { heat: () => 15, time: (usual) => Math.max(300, usual * 3) };
const jump = (what, before) => JUMP[what]?.(before) ?? 10;
const middle = (list) => list.toSorted((a, b) => a - b)[Math.floor(list.length / 2)];

// How much a line shakes by itself. A shaky line needs a bigger change.
const shake = (list, usual) => middle(list.map((v) => Math.abs(v - usual)));

function timeWords(t, long) {
  if (long) return 'on ' + moment(t);
  const yesterday = new Date(t * 1000).getDate() !== new Date().getDate();
  return 'at ' + clock(t) + (yesterday ? ' yesterday' : '');
}

// size is 0 when nothing happened.
export function changeOf(what, values, end, step) {
  const seen = values.map((v, i) => [v, i]).filter(([v]) => v !== null);
  const list = seen.map(([v]) => v);
  const few = Math.max(2, Math.round(values.length / 24));
  if (!list.length) return { words: 'No numbers yet', size: 0 };
  if (list.length < few * 3) return { words: 'Too new to compare', size: 0 };
  const when = (i) => timeWords(secondsAt(seen[i][1], values.length, end, step), values.length * step > 90000);
  const now = middle(list.slice(-few));
  const first = middle(list.slice(0, few));

  // The biggest jump that is still there now.
  let best = { size: 0 };
  for (let i = few; i <= list.length - few; i++) {
    const before = middle(list.slice(i - few, i));
    const after = middle(list.slice(i, i + few));
    const size = Math.abs(after - before);
    const stays = Math.sign(now - before) === Math.sign(after - before) && Math.abs(now - before) >= size * 0.6;
    if (size <= best.size || !stays || size < jump(what, Math.min(before, after))) continue;
    const shaky = Math.max(shake(list.slice(i - few, i), before), shake(list.slice(i, i + few), after));
    if (size >= shaky * 3) best = { size, before, after, i };
  }
  if (best.size) {
    // The moment itself is the biggest single step near there.
    let at = best.i;
    const up = Math.sign(best.after - best.before);
    for (let i = Math.max(1, best.i - few); i < Math.min(list.length, best.i + few); i++) {
      if ((list[i] - list[i - 1]) * up > (list[at] - list[at - 1]) * up) at = i;
    }
    return {
      words: `${up > 0 ? 'Went up' : 'Fell'} from ${say(what, best.before)} to ${say(what, best.after)} ${when(at)}`,
      size: best.size,
    };
  }
  const moved = Math.abs(now - first);
  const shaky = Math.max(shake(list.slice(0, few), first), shake(list.slice(-few), now));
  if (moved >= jump(what, Math.min(now, first)) && moved >= shaky * 3)
    return {
      words: `Slowly went ${now > first ? 'up' : 'down'} from ${say(what, first)} to ${say(what, now)}`,
      size: moved,
    };
  const usual = middle(list);
  const most = Math.max(...list);
  const high = PEAK[what] ? PEAK[what](usual) : Math.max(30, 60 - usual);
  if (most - usual >= high) return { words: `Went up to ${say(what, most)} ${when(list.indexOf(most))}`, size: 1 };
  return { words: 'As usual', size: 0 };
}
