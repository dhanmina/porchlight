// How hard a password is to guess. It counts like app/strength.go, and tools/check.sh compares both.
import { h } from './ui.js';

const KNOWN = (
  'password passwort passord porchlight qwertyuiop qwerty azerty asdfghjkl asdfgh zxcvbnm administrator ' +
  'admin welcome letmein iloveyou sunshine princess football baseball basketball superman batman ' +
  'pokemon dragon monkey master shadow michael jordan changeme default secret server homelab proxmox ' +
  'docker raspberry ubuntu google samsung iphone starwars whatever trustno hello login guest test root ' +
  'user love abc home wifi internet computer correcthorsebatterystaple rivercandlesevenmoon'
)
  .split(' ')
  .sort((a, b) => b.length - a.length);

export const LEVELS = ['easy', 'weak', 'good', 'strong'];

export function strength(password) {
  const all = [...password.toLowerCase()];
  const letters = all.filter((c) => /[\p{L}\p{Nd}]/u.test(c)).join('');
  const marks = all.length - [...letters].length; // spaces, dashes and others
  const text = [...KNOWN.reduce((t, word) => t.replaceAll(word, '\0'), letters)];
  const code = (i) => text[i].codePointAt(0);
  const isDigit = (c) => /\p{Nd}/u.test(c ?? '');
  let points = Math.min(marks, 4) * 0.5;
  text.forEach((c, i) => {
    // A year, and rows like 1234 or aaaa, count only once.
    if (i > 0) {
      const step = code(i) - code(i - 1);
      if (step === 0 || (Math.abs(step) === 1 && i > 1 && code(i - 1) - code(i - 2) === step)) return;
      if (['19', '20'].includes(text[i - 1] + c) && isDigit(text[i + 1]) && i + 3 <= text.length) return;
    }
    points += isDigit(c) ? 0.7 : 1;
  });
  // The same few letters again and again are not a long password.
  points = Math.min(points, new Set(text).size * 2);
  if (points < 4) return 'easy';
  if (points < 9 || [...password].length < 10) return 'weak';
  return points < 15 ? 'good' : 'strong';
}

const WORDS = {
  easy: ['Too easy to guess.', ' Use a few words together.'],
  weak: ['Weak.', ' Make it longer.'],
  good: ['Good.', ''],
  strong: ['Strong.', ''],
};

// The line under a box for a new password. It changes while you type.
export function strengthLine(field) {
  const line = h('p', { class: 'small strength', role: 'status' });
  const show = () => {
    if (!field.value) {
      line.className = 'small strength soft';
      line.textContent = 'A few words together are easy to remember.';
      return;
    }
    const level = strength(field.value);
    const [word, more] = WORDS[level];
    line.className = 'small strength ' + level;
    line.replaceChildren(h('b', {}, word), more);
  };
  field.addEventListener('input', show);
  show();
  return line;
}
