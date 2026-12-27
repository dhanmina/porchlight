// One file with everything, locked with the password of Porchlight.
import { ask, h, mark } from './ui.js';

// The browser downloads it like any other file, so big ones work too.
export function saveForm(finished) {
  const password = h('input', {
    class: 'field',
    type: 'password',
    name: 'password',
    autocomplete: 'current-password',
    required: true,
  });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, 'Save the file');
  const send = async (e) => {
    e.preventDefault();
    button.disabled = true;
    wrong.textContent = '';
    try {
      const { link } = await ask('POST', 'backup', { password: password.value });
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
    h('div', {}, button),
  );
}

// ask is a question before what is here now goes away. A new Porchlight has nothing yet.
export function restoreForm(question) {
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
  const button = h('button', { class: 'button main' }, 'Get everything back');
  const send = async (e) => {
    e.preventDefault();
    if (!file.files[0]) {
      wrong.textContent = 'Choose the file first.';
      return;
    }
    if (question && !(await question())) return;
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
      waitForStart();
    } catch (err) {
      wrong.textContent = err.message;
      button.disabled = false;
      button.textContent = 'Get everything back';
    }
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
