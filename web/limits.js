// The limits that send a message: what makes sense for one, and what is over it already.
import { heat, percent, toHeat } from './ui.js';
import { connected } from './messages.js';

// The server refuses anything outside of these too.
/** @type {[number, number]} */
export const PERCENTS = [10, 100];
/** @returns {[number, number]} */
export const degrees = () => [Math.round(toHeat(30)), Math.round(toHeat(100))];

// The main disk belongs to its server, so a drive that is the same one sends nothing itself.
const near = (a, b, most) => Math.abs(a - b) < most;
export const isMainDisk = (t, d) =>
  t.diskTotal > 0 && near(d.total, t.diskTotal, t.diskTotal * 0.07) && near(d.used, t.diskUsed, t.diskTotal * 0.02);

/**
 * What is over a limit, and Porchlight did not say it yet.
 * @typedef {{t: any, d?: any, v: number | null | undefined, limit: number}} Look
 * @param {any} state
 * @param {'disk' | 'memory' | 'heat'} kind
 * @param {Look[]} list
 * @param {boolean} [named] say its name, because the limit is for many
 */
export function overNow(state, kind, list, named = false) {
  const { paused } = state.settings;
  const isPaused = (id) => (paused[id] || 0) > state.now;
  if (!connected(state).length || isPaused('')) return '';
  /** @param {Look} x */
  const told = ({ t, d }) =>
    state.problems.some(
      (p) => p.thing === t.id && p.kind === kind && (d ? p.drives?.includes(d.id) : !p.drives?.length),
    );
  const over = list
    .filter((x) => x.v != null && x.v > x.limit && x.t.status === 'working' && !x.t.okayOff)
    .filter((x) => !isPaused(x.t.id) && !x.d?.gone && !told(x))
    .sort((a, b) => (b.v ?? 0) - (a.v ?? 0));
  if (!over.length) return '';
  const [{ t, d, v }] = over;
  const name = named ? (d || t).name : 'It';
  const words =
    over.length > 1
      ? `${name} and ${over.length - 1} more are over it`
      : `${name} is ${kind === 'heat' ? heat(v) : percent(v)}`;
  return `${words} now, so you get a message ${kind === 'memory' ? 'in 10 minutes' : 'right away'}.`;
}

// Everything that follows the number for all.
export function overAll(state, key, limit) {
  const servers = state.things.filter((t) => t.server);
  const drives = servers.flatMap((t) => (t.drives || []).map((d) => ({ t, d })));
  const own = ({ t, d }) => t.ownDrives?.[d.id] ?? {};
  if (key === 'heat' || key === 'memory')
    return overNow(
      state,
      key,
      servers.filter((t) => t.own[key] == null).map((t) => ({ t, v: t[key], limit })),
      true,
    );
  if (key === 'disk')
    return overNow(
      state,
      key,
      [
        ...servers.filter((t) => t.own.disk == null).map((t) => ({ t, v: t.disk, limit })),
        ...drives
          .filter((x) => x.t.own.disk == null && own(x).disk == null && !isMainDisk(x.t, x.d))
          .map((x) => ({ ...x, v: x.d.disk, limit })),
      ],
      true,
    );
  return overNow(
    state,
    'heat',
    drives
      .filter((x) => (x.d.kind === 'hdd') === (key === 'heatHdd') && own(x).heat == null)
      .map((x) => ({ ...x, v: x.d.heat, limit })),
    true,
  );
}
