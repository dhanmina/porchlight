import { h, mark, ask } from './ui.js';

export function loginPage(isNew, done) {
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
  return h(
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
  );
}
