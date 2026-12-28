// Draws a QR code, always of one size (33 squares), for up to 78 letters.
import { s } from './ui.js';

const SIZE = 33;
const DATA = 80; // bytes for the text
const SPARE = 20; // bytes to repair it, when a part is hard to read
export const MOST_LETTERS = DATA - 2;

// The numbers for the repair bytes: powers of 2 in the field that QR codes use.
const powers = [];
const logs = [];
for (let i = 0, x = 1; i < 255; i++) {
  powers[i] = x;
  logs[x] = i;
  x = (x << 1) ^ (x > 127 ? 0x11d : 0);
}
const times = (a, b) => (a && b ? powers[(logs[a] + logs[b]) % 255] : 0);

function bytesOf(text) {
  const bits = [];
  const push = (value, count) => {
    for (let n = count - 1; n >= 0; n--) bits.push((value >> n) & 1);
  };
  const letters = new TextEncoder().encode(text);
  push(4, 4); // plain bytes
  push(letters.length, 8);
  for (const x of letters) push(x, 8);
  push(0, 4);
  while (bits.length % 8) bits.push(0);
  const data = [];
  for (let i = 0; i < bits.length; i += 8) data.push(parseInt(bits.slice(i, i + 8).join(''), 2));
  for (let i = 0; data.length < DATA; i++) data.push(i % 2 ? 17 : 236);
  return data;
}

function repairOf(data) {
  let divisor = [1];
  for (let i = 0; i < SPARE; i++) {
    const next = [...divisor, 0];
    divisor.forEach((x, k) => {
      next[k + 1] ^= times(x, powers[i]);
    });
    divisor = next;
  }
  const rest = new Array(SPARE).fill(0);
  for (const x of data) {
    const first = x ^ rest.shift();
    rest.push(0);
    for (let k = 0; k < SPARE; k++) rest[k] ^= times(divisor[k + 1], first);
  }
  return rest;
}

// True for a dark square. Exported so a test can read it.
export function squares(text) {
  const dark = Array.from({ length: SIZE }, () => new Array(SIZE).fill(null));
  const set = (x, y, on) => {
    if (x >= 0 && y >= 0 && x < SIZE && y < SIZE) dark[y][x] = Boolean(on);
  };
  // The three big corners, the small one, and the two dotted lines.
  for (const [cx, cy] of [
    [3, 3],
    [SIZE - 4, 3],
    [3, SIZE - 4],
  ])
    for (let y = -4; y <= 4; y++)
      for (let x = -4; x <= 4; x++) {
        const ring = Math.max(Math.abs(x), Math.abs(y));
        set(cx + x, cy + y, ring !== 2 && ring !== 4);
      }
  for (let y = -2; y <= 2; y++)
    for (let x = -2; x <= 2; x++) set(26 + x, 26 + y, Math.max(Math.abs(x), Math.abs(y)) !== 1);
  for (let i = 8; i < SIZE - 8; i++) {
    set(i, 6, i % 2 === 0);
    set(6, i, i % 2 === 0);
  }
  // Which repair level and which pattern: always the same, so always these 15 squares.
  const about = 0b111011111000100;
  const bit = (n) => (about >> n) & 1;
  for (let n = 0; n < 6; n++) set(8, n, bit(n));
  set(8, 7, bit(6));
  set(8, 8, bit(7));
  set(7, 8, bit(8));
  for (let n = 9; n < 15; n++) set(14 - n, 8, bit(n));
  for (let n = 0; n < 8; n++) set(SIZE - 1 - n, 8, bit(n));
  for (let n = 8; n < 15; n++) set(8, SIZE - 15 + n, bit(n));
  set(8, SIZE - 8, true);

  // The text goes in from the bottom right, two squares wide, up and down.
  const data = bytesOf(text);
  const all = [...data, ...repairOf(data)];
  let at = 0;
  for (let right = SIZE - 1; right > 0; right -= 2) {
    if (right === 6) right = 5; // the dotted line
    for (let i = 0; i < SIZE; i++)
      for (const x of [right, right - 1]) {
        const y = (right + 1) & 2 ? i : SIZE - 1 - i;
        if (dark[y][x] !== null) continue;
        const on = (all[at >> 3] >> (7 - (at & 7))) & 1;
        dark[y][x] = Boolean(on ^ Number((x + y) % 2 === 0));
        at++;
      }
  }
  return dark;
}

// A white field around it belongs to a QR code, also on a dark page.
export function qr(text, name) {
  const path = squares(text)
    .flatMap((row, y) => row.map((on, x) => (on ? `M${x + 4} ${y + 4}h1v1h-1z` : '')))
    .join('');
  return s(
    'svg',
    { class: 'qr', viewBox: `0 0 ${SIZE + 8} ${SIZE + 8}`, role: 'img', 'aria-label': name },
    s('path', { d: `M0 0h${SIZE + 8}v${SIZE + 8}H0z`, fill: '#fff' }),
    s('path', { d: path, fill: '#1a1f1d', 'shape-rendering': 'crispEdges' }),
  );
}
