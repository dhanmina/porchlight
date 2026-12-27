import { h, mark, ask, command } from './ui.js';
import { restoreForm } from './backup.js';

// A new server gets everything from the old one.
function restorePage(back) {
  return h(
    'main',
    { class: 'login' },
    mark(68, 'wait'),
    h('h1', {}, 'Get everything back'),
    h('p', { class: 'soft' }, 'Your settings, history and connections come from the file.'),
    restoreForm(),
    h('p', { class: 'gap' }, h('button', { class: 'link', type: 'button', onclick: back }, 'Start without a backup')),
  );
}

// Nobody may choose the password here, so it says where to do it.
function closedPage() {
  return h(
    'main',
    { class: 'login' },
    mark(68, 'off'),
    h('h1', {}, 'Choose a password on the server'),
    h(
      'p',
      { class: 'soft' },
      'The file with the passwords is gone. Your servers and history are still here, so not everybody may choose a new one.',
    ),
    h('p', { class: 'soft gap' }, 'With Docker, run this on the server. Then open this page again.'),
    command('docker exec -it porchlight /porchlight password'),
  );
}

export function loginPage({ new: isNew, closed }, done) {
  if (closed) return closedPage();
  const field = h('input', {
    class: 'field',
    type: 'password',
    name: 'password',
    autocomplete: isNew ? 'new-password' : 'current-password',
    required: true,
    minlength: isNew ? 8 : 1,
  });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, isNew ? 'Start' : 'Sign in');
  const send = async (e) => {
    e.preventDefault();
    button.disabled = true;
    try {
      await ask('POST', isNew ? 'start' : 'login', {
        password: field.value,
        zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      });
      done();
    } catch (err) {
      wrong.textContent = err.message;
      button.disabled = false;
      field.select();
    }
  };
  setTimeout(() => field.focus());
  const page = h(
    'main',
    { class: 'login' },
    mark(68, isNew ? 'wait' : 'on'),
    h('h1', {}, isNew ? 'Welcome to Porchlight' : 'Porchlight'),
    h(
      'p',
      { class: 'soft' },
      isNew
        ? 'It watches your servers and websites, and tells you when something is wrong. First, choose a password.'
        : 'Sign in to see how everything is.',
    ),
    h(
      'form',
      { class: 'form', onsubmit: send },
      h('input', { type: 'text', name: 'username', value: 'porchlight', autocomplete: 'username', hidden: true }),
      h('label', {}, h('span', {}, 'Password'), isNew && h('small', {}, 'At least 8 letters or numbers'), field),
      wrong,
      h('div', {}, button),
    ),
    isNew &&
      h(
        'p',
        { class: 'gap' },
        h(
          'button',
          { class: 'link', type: 'button', onclick: (e) => openBackup(e.currentTarget.closest('main')) },
          'I have a backup',
        ),
      ),
  );
  const openBackup = (now) => {
    const other = restorePage(() => other.replaceWith(page));
    now.replaceWith(other);
  };
  return page;
}
