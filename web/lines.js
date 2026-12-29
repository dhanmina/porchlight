// What can be drawn: every server, website and drive that has a line.
import { WHAT, ask, big } from './ui.js';

export const RANGES = ['hour', 'day', 'week', 'month'];
export const MOST_PINNED = 4; // graphs on the Overview
export const MOST = 3; // more lines in one graph lie on top of each other

// With one server that has drives, everybody knows where they are.
const inServer = (state, t) => (state.things.filter((x) => x.drives?.length).length > 1 ? t.name + ': ' : '');

// Everything that has a line for this. "pve:1234" is a drive of pve.
export const linesOf = (state, what) =>
  state.things
    .filter((t) => t.kind !== 'container') // nothing to draw
    .filter((t) => (what === 'time' ? !t.server : t.server && (what !== 'heat' || t.host)))
    .flatMap((t) => [
      {
        id: t.id,
        name: what === 'heat' ? t.name + ' CPU' : t.name,
        status: t.status,
        now: what === 'time' ? t.ms : t[what],
        was: what === 'heat' && t.wasHot,
      },
      ...(t.drives || [])
        .filter((d) => !d.gone && d[what] != null)
        .map((d) => ({ id: t.id + ':' + d.id, name: inServer(state, t) + d.name, status: t.status, now: d[what] })),
    ])
    .filter((l) => what !== 'heat' || l.now != null || l.was);

export function nameOf(state, id, what) {
  const [thing, drive] = id.split(':');
  const t = state.things.find((x) => x.id === thing);
  if (!t || !drive) return t ? t.name + (what === 'heat' ? ' CPU' : '') : 'Removed';
  return inServer(state, t) + (t.drives?.find((d) => d.id === drive)?.name ?? t.driveNames?.[drive] ?? 'a drive');
}

// Above this number the normal alerts send a message. 0 when there is no alert.
export function limitOf(state, id, what) {
  const [thing, drive] = id.split(':');
  const t = state.things.find((x) => x.id === thing);
  const a = state.settings.alerts;
  if (!t || !['memory', 'disk', 'heat'].includes(what)) return 0;
  const d = drive && t.drives?.find((x) => x.id === drive);
  if (d) {
    const own = t.ownDrives?.[drive]?.[what];
    return own ?? (what === 'heat' ? (d.kind === 'hdd' ? a.heatHdd : a.heatNvme) : (t.own.disk ?? a.disk));
  }
  return t.own[what] ?? a[what];
}

// Lines of one server have its name in the title: "Mini PC memory".
export function titleOf(g, state) {
  if (g.name) return g.name;
  const [id] = g.things;
  const server = (x) => x.split(':')[0];
  const one =
    state &&
    (g.things.length === 1
      ? g.names?.[id] || nameOf(state, id, g.what)
      : g.things.every((x) => server(x) === server(id)) && state.things.find((t) => t.id === server(id))?.name);
  return one ? `${one} ${WHAT[g.what]}` : big(WHAT[g.what]);
}

// When nobody checked, for all lines of one graph together.
export function gapsFor(lines, { gaps }) {
  const all = lines.map((l) => gaps[l.id] ?? []);
  const whole = all.toSorted((a, b) => b.length - a.length)[0] ?? [];
  return whole.map((g) => {
    const same = all.every((list) => (list.find((x) => x.end === g.end)?.word ?? g.word) === g.word);
    return { ...g, word: same || !g.word ? g.word : 'Not checked' };
  });
}

// Porchlight gives 40 lines at a time.
export async function historyOf(what, range, ids) {
  let all = null;
  for (let i = 0; i < ids.length; i += 40) {
    const next = await ask('GET', `history?what=${what}&range=${range}&things=${ids.slice(i, i + 40).join(',')}`);
    all = all
      ? {
          ...all,
          lines: { ...all.lines, ...next.lines },
          downs: { ...all.downs, ...next.downs },
          gaps: { ...all.gaps, ...next.gaps },
        }
      : { ...next, what, range };
  }
  return all;
}
