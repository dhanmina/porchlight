// The moment after the sign-in: the porch light goes on, and one line says how things are.
import { h, counted, mark, moodOf } from './ui.js';
import { topLine } from './overview.js';

const MOST = 3;

// What is wrong comes first, by name. Without a problem it is the same line as on the Overview.
function linesOf(app) {
  const { problems } = app.state;
  if (!problems.length || app.lost) return [topLine(app).text];
  const lines = problems.slice(0, MOST).map((p) => p.title + '.');
  if (problems.length > MOST) lines.push(`And ${counted(problems.length - MOST, 'more problem', 'more problems')}.`);
  return lines;
}

// It never holds anybody up: a press or a key goes on at once.
export function welcome(app, root, isNew) {
  const lines = isNew ? ['Porchlight looks at everything for the first time.'] : linesOf(app);
  // Not sure is not a warm light.
  const mood = moodOf(app) === 'on' && topLine(app).late ? 'wait' : moodOf(app);
  root.replaceChildren(
    h(
      'main',
      { class: 'login welcome', role: 'status' },
      h('span', { class: 'lamp ' + mood }, mark(68, mood)),
      h('h1', {}, isNew ? 'You are all set' : 'Welcome back'),
      lines.map((line) => h('p', { class: app.state.problems.length ? '' : 'soft' }, line)),
    ),
  );
  return /** @type {Promise<void>} */ (
    new Promise((done) => {
      const go = () => {
        clearTimeout(timer);
        removeEventListener('pointerdown', go);
        removeEventListener('keydown', go);
        done();
      };
      const timer = setTimeout(go, app.state.problems.length ? 2200 : 1300);
      addEventListener('pointerdown', go);
      addEventListener('keydown', go);
    })
  );
}
