import { h, mark, ask, passwordBox } from './ui.js';
import { restoreForm } from './backup.js';
import { strengthLine } from './strength.js';
import { codeBox, isSpare } from './second.js';

const HELP = 'https://github.com/dhanmina/porchlight/blob/main/docs/help.md';

// A new server gets everything from the old one.
function restorePage(back) {
  return h(
    'main',
    { class: 'login' },
    mark(68, 'wait'),
    h('h1', {}, 'Get everything back'),
    h('p', { class: 'soft' }, 'Your settings, history and connections come from the file.'),
    restoreForm(true),
    h('p', { class: 'gap' }, h('button', { class: 'link', type: 'button', onclick: back }, 'Start without a backup')),
  );
}

// Nobody may choose the password here, so it says where to do it.
function closedPage() {
  return h(
    'main',
    { class: 'login' },
    mark(68, 'off'),
    h('h1', {}, 'Nobody can sign in right now'),
    h('p', { class: 'soft' }, 'Only the owner can fix this, on the server itself.'),
    h(
      'p',
      { class: 'gap' },
      h('a', { class: 'link', href: HELP, target: '_blank', rel: 'noopener' }, 'How the owner fixes it'),
    ),
  );
}

// The second step: the code from the phone, or a spare one.
function codePage(ticket, done, back) {
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, 'Sign in');
  const words = h('p', { class: 'soft' });
  const title = h('h1');
  const name = h('span');
  const place = h('span');
  const help = h('div', { class: 'gap' });
  let input;
  const send = async (e) => {
    e.preventDefault();
    if (button.disabled) return;
    // Only a few tries are allowed, so half a code is never sent.
    const isDigits = input.name === 'code';
    if (isDigits ? input.value.length < 6 : !isSpare(input.value)) {
      wrong.textContent = isDigits
        ? 'The code has 6 digits.'
        : 'A spare code has 10 letters and digits, like abcde-23456.';
      return input.focus();
    }
    button.disabled = true;
    button.textContent = 'Signing in';
    wrong.textContent = '';
    try {
      await ask('POST', 'login/code', { ticket, code: input.value });
      return done();
    } catch (err) {
      if (err.status === 410) return back(err.message);
      wrong.textContent = err.message;
    }
    button.textContent = 'Sign in';
    button.disabled = false;
    input.select();
  };
  const show = (spare, typed = '') => {
    wrong.textContent = '';
    input = spare
      ? h('input', { class: 'field code', type: 'text', autocomplete: 'off', autocapitalize: 'none', required: true })
      : codeBox(
          () => form.requestSubmit(),
          (text) => show(true, text),
        );
    title.textContent = spare ? 'A spare code' : 'The code from your phone';
    words.textContent = spare
      ? 'Type one of the spare codes that you saved. Each one works once.'
      : 'Open the password app on your phone.';
    name.textContent = spare ? 'Spare code' : 'The 6 digits';
    if (typed) input.value = typed;
    place.replaceChildren(input);
    help.replaceChildren(
      h(
        'button',
        { class: 'link', type: 'button', onclick: () => show(!spare) },
        spare ? 'I have my phone' : 'I lost my phone',
      ),
    );
    setTimeout(() => input.focus());
  };
  const form = h('form', { class: 'form', onsubmit: send }, h('label', {}, name, place), wrong, h('div', {}, button));
  show(false);
  return h('main', { class: 'login' }, mark(68, 'wait'), title, words, form, help);
}

export function loginPage({ new: isNew, closed }, done, why = '') {
  if (closed) return closedPage();
  const { input: field, box } = passwordBox({ autocomplete: isNew ? 'new-password' : 'current-password' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, isNew ? 'Start' : 'Sign in');
  const ready = () => {
    button.disabled = false;
    button.textContent = isNew ? 'Start' : 'Sign in';
  };
  // Too many tries: the button says how long, and then it works again.
  const count = (left) => {
    if (left <= 0) {
      wrong.textContent = '';
      ready();
      return field.focus();
    }
    button.textContent = `Wait ${left} second${left === 1 ? '' : 's'}`;
    setTimeout(() => count(left - 1), 1000);
  };
  const send = async (e) => {
    e.preventDefault();
    if (button.disabled) return;
    button.disabled = true;
    button.textContent = isNew ? 'Starting' : 'Signing in';
    wrong.textContent = '';
    try {
      const { ticket } = await ask('POST', isNew ? 'start' : 'login', {
        password: field.value,
        zone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      });
      if (!ticket) return done();
      ready();
      field.value = '';
      const second = codePage(ticket, done, (words) => {
        second.replaceWith(page);
        wrong.textContent = words;
        field.focus();
      });
      wrong.textContent = '';
      page.replaceWith(second);
    } catch (err) {
      wrong.textContent = err.message;
      const [, seconds] = err.message.match(/Wait (\d+) second/) ?? [];
      if (seconds) return count(Number(seconds));
      ready();
      field.select();
    }
  };
  setTimeout(() => field.focus());
  const page = h(
    'main',
    { class: 'login' },
    mark(68, 'wait'), // the light goes on after the sign-in
    h('h1', {}, isNew ? 'Welcome to Porchlight' : 'Porchlight'),
    h(
      'p',
      { class: 'soft' },
      isNew
        ? 'It watches your servers and websites, and tells you when something is wrong. First, choose a password.'
        : why || 'Sign in to see how everything is.',
    ),
    h(
      'form',
      { class: 'form', onsubmit: send },
      h('input', { type: 'text', name: 'username', value: 'porchlight', autocomplete: 'username', hidden: true }),
      h('label', {}, h('span', {}, 'Password'), box, isNew && strengthLine(field)),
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
