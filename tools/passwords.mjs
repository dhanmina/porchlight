// Compares the page with the examples that app/strength_test.go uses.
import { readFileSync } from 'node:fs';
import { strength } from '../web/strength.js';

let wrong = 0;
for (const line of readFileSync(new URL('passwords.txt', import.meta.url), 'utf8').trim().split('\n')) {
  const at = line.indexOf(' ');
  const [want, password] = [line.slice(0, at), line.slice(at + 1)];
  const got = strength(password);
  if (got === want) continue;
  wrong++;
  console.log(`"${password}" is ${got}, want ${want}`);
}
process.exit(wrong ? 1 : 0);
