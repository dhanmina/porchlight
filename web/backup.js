// One file with everything, locked with the password of Porchlight.
import { ask, clock, h, mark, sure } from './ui.js';

// "December 27, 10:58 PM, with 14 servers and websites"
export function aboutBackup({ at, things, containers }) {
  const parts = [
    things > 0 && `${things} ${things === 1 ? 'server or website' : 'servers and websites'}`,
    containers > 0 && `${containers} ${containers === 1 ? 'container' : 'containers'}`,
  ].filter(Boolean);
  return dayAndTime(at) + (parts.length ? ', with ' + parts.join(', and ') : '');
}

// The browser downloads it like any other file, so big ones work too.
export function saveForm(finished, changePassword) {
  const password = h('input', {
    class: 'field',
    type: 'password',
    name: 'password',
    autocomplete: 'current-password',
    required: true,
  });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, 'Save the file');
  const warning = h('div');
  const save = async (anyway) => {
    button.disabled = true;
    wrong.textContent = '';
    try {
      const { link, weak } = await ask('POST', 'backup', { password: password.value, anyway });
      if (weak) {
        button.hidden = true;
        warning.replaceChildren(
          h(
            'p',
            { class: 'warn' },
            'Your password is easy to guess, and this file has your connections in it. Change it first.',
          ),
          h(
            'div',
            { class: 'buttons gap' },
            h('button', { class: 'button main', type: 'button', onclick: changePassword }, 'Change it'),
            h('button', { class: 'button', type: 'button', onclick: () => save(true) }, 'Save anyway'),
          ),
        );
        return;
      }
      const a = h('a', { href: link, download: '', hidden: true });
      document.body.append(a);
      a.click();
      a.remove();
      finished();
    } catch (err) {
      wrong.textContent = err.message;
      button.disabled = false;
      password.select();
    }
  };
  const send = (e) => {
    e.preventDefault();
    save(false);
  };
  password.addEventListener('input', () => {
    warning.replaceChildren();
    button.hidden = button.disabled = false;
  });
  return h(
    'form',
    { class: 'form backup-form', onsubmit: send },
    h(
      'label',
      {},
      h('span', {}, 'Your Porchlight password'),
      h('small', {}, 'It locks the file. You need it again to get everything back.'),
      password,
    ),
    wrong,
    warning,
    h('div', {}, button),
  );
}

// First it checks the file and the password. Then it asks, because what is here now goes away.
// A new Porchlight has nothing yet, so there it does not ask.
export function restoreForm(isNew) {
  const words = isNew ? 'Get everything back' : 'Check the backup';
  const file = h('input', { type: 'file', hidden: true });
  const name = h('span', { class: 'soft file-name' }, 'Its name begins with "porchlight"');
  const choose = h('button', { class: 'button', type: 'button', onclick: () => file.click() }, 'Choose the file');
  file.addEventListener('change', () => {
    if (!file.files[0]) return;
    name.textContent = file.files[0].name;
    name.classList.remove('soft');
    choose.textContent = 'Choose another';
    wrong.textContent = '';
    password.focus();
  });
  const password = h('input', {
    class: 'field',
    type: 'password',
    name: 'password',
    autocomplete: 'current-password',
    required: true,
  });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, words);
  const send = async (e) => {
    e.preventDefault();
    if (!file.files[0]) {
      wrong.textContent = 'Choose the file first.';
      return;
    }
    button.disabled = true;
    button.textContent = 'Reading the file';
    wrong.textContent = '';
    try {
      const body = new FormData();
      body.append('password', password.value); // it comes before the file
      body.append('file', file.files[0]);
      const res = await fetch('/api/restore', { method: 'POST', body }).catch(() => {
        throw new Error('The file did not arrive. Try again.');
      });
      if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || 'That did not work.');
      const found = await res.json();
      const text = `This backup is from ${aboutBackup(found)}. What is here now goes away.`;
      const yes = isNew || (await sure('Replace everything here?', text, 'Replace it'));
      await ask('POST', 'restore/use', { id: found.id, no: !yes });
      if (yes) {
        waitForStart();
        return;
      }
    } catch (err) {
      wrong.textContent = err.message;
    }
    button.disabled = false;
    button.textContent = words;
  };
  return h(
    'form',
    { class: 'form backup-form', onsubmit: send },
    h('div', { class: 'file-row' }, choose, file, name),
    h(
      'label',
      {},
      h('span', {}, 'Password of the backup'),
      h('small', {}, 'Your Porchlight password from that day'),
      password,
    ),
    wrong,
    h('div', {}, button),
  );
}

// "December 27, 11:20 PM"
export const dayAndTime = (at) =>
  `${new Date(at * 1000).toLocaleDateString([], { month: 'long', day: 'numeric' })}, ${clock(at)}`;

// What was here before a restore and the backup change places, so this can be taken back too.
export async function undoRestore({ at, undone }) {
  const [title, yes] = undone ? ['Use the backup again?', 'Use it'] : ['Undo the restore?', 'Undo'];
  const text = `Everything is like on ${dayAndTime(at)} again, also your password from then. You can take this back for 7 days.`;
  if (!(await sure(title, text, yes, 'main'))) return;
  await ask('POST', 'restore/undo');
  waitForStart();
}

// Porchlight starts again with the old data, and this device is signed in already.
function waitForStart() {
  document.body.replaceChildren(
    h(
      'main',
      { class: 'login', role: 'status' },
      mark(68, 'wait'),
      h('h1', {}, 'Everything is coming back'),
      h('p', { class: 'soft' }, 'This takes a few seconds. The page goes on by itself.'),
    ),
  );
  const look = async () => {
    try {
      if ((await ask('GET', 'hello')).signedIn) {
        location.href = '/';
        return;
      }
    } catch {
      // it is still starting
    }
    setTimeout(look, 1000);
  };
  setTimeout(look, 1500);
}
