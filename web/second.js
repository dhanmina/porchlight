// The code at sign-in: turning it on in three steps, and changing it later.
import { h, ask, command, isPhone, passwordBox } from './ui.js';
import { choice } from './rows.js';
import { qr } from './qr.js';

// Only the owner sees this: in the file with the spare codes, never at the sign-in.
const LAST_WAY = 'docker exec -it porchlight /porchlight password';
const APPS = 'Works with Apple Passwords, Google Authenticator, 1Password, Bitwarden and others.';

const SPARE = /^[a-z0-9]{5}[-\s]?[a-z0-9]{5}$/i;
export const isSpare = (text) => SPARE.test(text.trim());

// A box for the 6 digits. It goes on by itself after the last one. Somebody who pastes a spare
// code here gets it back in the right box, when there is one.
/** @param {() => void} full @param {(text: string) => void} [spare] */
export function codeBox(full, spare) {
  const input = h('input', {
    class: 'field code',
    type: 'text',
    name: 'code',
    inputmode: 'numeric',
    autocomplete: 'one-time-code',
    required: true,
    oninput: () => {
      if (spare && isSpare(input.value)) return spare(input.value.trim());
      input.value = input.value.replace(/\D/g, '').slice(0, 6);
      if (input.value.length === 6) full();
    },
  });
  return input;
}

// A form with its own error text. Its button waits while the answer is on its way.
function step(name, work, ...parts) {
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, name);
  const send = async (e) => {
    e.preventDefault();
    if (button.disabled) return;
    button.disabled = true;
    wrong.textContent = '';
    try {
      await work();
    } catch (err) {
      wrong.textContent = err.message;
      form.querySelector('.code')?.select();
    }
    button.disabled = false;
  };
  const form = h('form', { class: 'form', onsubmit: send }, ...parts, wrong, h('div', { class: 'buttons' }, button));
  return form;
}

function spareList(codes) {
  const text = codes.join('\n');
  const file = URL.createObjectURL(
    new Blob(
      [
        `Spare codes for Porchlight, ${location.host}\nEach one works once.\n\n${text}\n\nNo code left? Run this on the server. It makes a new password, and turns the code off.\n${LAST_WAY}\n`,
      ],
      {
        type: 'text/plain',
      },
    ),
  );
  return [
    command(text, 'spare'),
    h('p', {}, h('a', { class: 'link', href: file, download: 'porchlight-spare-codes.txt' }, 'Save them as a file')),
  ];
}

export function turnOnForm(done) {
  const place = h('div', { class: 'steps' });
  const go = (n, ...parts) => {
    place.replaceChildren(h('p', { class: 'small soft' }, `Step ${n} of 3`), ...parts);
    place.querySelector('input')?.focus();
  };

  const askPassword = () => {
    const { input, box } = passwordBox({ autocomplete: 'current-password' });
    go(
      1,
      h(
        'p',
        { class: 'soft' },
        'After your password, Porchlight also asks for a code from your phone. So a stolen password alone opens nothing.',
      ),
      step(
        'Go on',
        async () => showKey(await ask('POST', 'second', { password: input.value })),
        h('label', {}, h('span', {}, 'Your Porchlight password'), box),
      ),
    );
  };

  const showKey = ({ key, link }) => {
    const code = codeBox(() => form.requestSubmit());
    const form = step(
      'Check it',
      async () => showSpare((await ask('POST', 'second/code', { code: code.value })).spare),
      h('label', {}, h('span', {}, 'Then type the 6 digits that it shows'), code),
    );
    const letters = [
      h('p', { class: 'small soft' }, 'Or type this key in the app:'),
      command(key.match(/.{1,4}/g).join(' ')),
    ];
    if (isPhone()) {
      go(
        2,
        h('p', {}, h('a', { class: 'button main', href: link }, 'Add to my password app')),
        h('p', { class: 'small soft' }, APPS),
        ...letters,
        form,
      );
      return;
    }
    go(
      2,
      h(
        'div',
        { class: 'share-link' },
        qr(link, 'QR code for your password app'),
        h(
          'div',
          { class: 'steps' },
          h('p', { class: 'strong' }, 'Scan this with the password app on your phone'),
          h('p', { class: 'small soft' }, APPS),
          ...letters,
        ),
      ),
      form,
    );
  };

  const showSpare = (codes) =>
    go(
      3,
      h('h3', {}, 'Save these spare codes'),
      h('p', { class: 'soft' }, 'If you lose your phone, one of them lets you in. Each one works once.'),
      ...spareList(codes),
      step('I saved them, turn it on', async () => {
        await ask('POST', 'second/on');
        await done();
      }),
    );

  askPassword();
  return place;
}

// Both need the password and a code, so nobody who finds your device open can turn it off.
export function changeForm(done) {
  const place = h('div', { class: 'steps' });
  const { input, box } = passwordBox({ autocomplete: 'current-password' });
  const code = h('input', { class: 'field code', type: 'text', autocomplete: 'one-time-code', required: true });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const send = async (e) => {
    e.preventDefault();
    const what = e.submitter?.value || 'spare';
    wrong.textContent = '';
    try {
      const out = await ask('POST', 'second/' + what, { password: input.value, code: code.value });
      if (what === 'off') return done('Turned off. Your password is enough again.');
      place.replaceChildren(
        h('h3', {}, 'Your new spare codes'),
        h('p', { class: 'soft' }, 'The old ones do not work any more. Each one works once.'),
        ...spareList(out.spare),
        h('p', {}, h('button', { class: 'button main', type: 'button', onclick: () => done('') }, 'I saved them')),
      );
    } catch (err) {
      wrong.textContent = err.message;
    }
  };
  place.append(
    h(
      'form',
      { class: 'form', onsubmit: send },
      h('label', {}, h('span', {}, 'Your Porchlight password'), box),
      h('label', {}, h('span', {}, 'The code from your phone'), h('small', {}, 'Or a spare code'), code),
      wrong,
      h(
        'div',
        { class: 'buttons' },
        h('button', { class: 'button', value: 'spare' }, 'New spare codes'),
        h('button', { class: 'button', value: 'off' }, 'Turn it off'),
      ),
    ),
  );
  return place;
}

const left = (n) =>
  n ? `On. ${n} spare ${n === 1 ? 'code' : 'codes'} left` : 'On. No spare codes left, make new ones';

export function secondRow(app, page) {
  const { second, settings } = app.state;
  const finish = async (words) => {
    await app.refresh();
    page.back(words);
  };
  const press = (e) =>
    second.on
      ? page.open('Code at sign-in', '', () => changeForm(finish), e.currentTarget)
      : page.open(
          'Code at sign-in',
          '',
          () => turnOnForm(() => finish('Turned on. Other devices have to sign in again.')),
          e.currentTarget,
        );
  return choice({
    name: 'Code at sign-in',
    help: second.on
      ? left(second.left)
      : settings.hadCode
        ? 'It was on before the move. Turn it on again.'
        : 'After your password, a code from your phone',
    field: h('button', { class: 'button', type: 'button', onclick: press }, second.on ? 'Change' : 'Turn on'),
  });
}
