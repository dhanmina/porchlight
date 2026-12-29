// Settings, Messages: Telegram, Discord, ntfy and email. More than one can be on.
import { ask, command, h, moment, sure } from './ui.js';
import { watchRows } from './watch.js';
import { choice, oneAtATime, openers, saver, toggle } from './rows.js';

export const WAYS = {
  telegram: ['Telegram', 'From your own bot, which is free', 'Use another bot'],
  discord: ['Discord', 'In a channel of your server', 'Use another channel'],
  ntfy: ['ntfy', 'A free app that shows a notification. No account needed.', 'Use another name'],
  email: ['Email', 'From your own email address', 'Use another address'],
};
export const connected = (s) => Object.keys(WAYS).filter((w) => s.ways[w].connected);
export const broken = (s) => connected(s).filter((w) => s.ways[w].error);

// Another page may ask to open one of them.
let wanted = '';
export const openWay = (way) => (wanted = way);

const field = (props) => h('input', { class: 'field', required: true, autocomplete: 'off', ...props });
const label = (name, help, input) => h('label', {}, h('span', {}, name), help && h('small', {}, help), input);

// The end of every form: Save, Send a test and Cancel. values() gives what was typed.
/** @param {{values: () => object, path: string, sent: (answer: any) => string, saved: () => any, onError?: (e: any) => void}} form */
function finish({ values, path, sent, saved, onError }) {
  const good = h('p', { class: 'right-text', role: 'status' });
  const bad = h('p', { class: 'wrong-text', role: 'alert' });
  const test = h('button', { class: 'button', type: 'button' }, 'Send a test');
  const button = h('button', { class: 'button main' }, 'Save');
  const run = async (pressed, busy, work) => {
    const words = pressed.textContent;
    test.disabled = button.disabled = true;
    pressed.textContent = busy;
    good.textContent = bad.textContent = '';
    try {
      await work();
    } catch (e) {
      onError?.(e);
      bad.textContent = e.message + (pressed === button ? ' Nothing was saved.' : '');
    }
    test.disabled = button.disabled = false;
    pressed.textContent = words;
  };
  test.addEventListener('click', () => {
    if (!test.closest('form').reportValidity()) return;
    run(test, 'Sending', async () => {
      good.textContent = sent(await ask('POST', path, { ...values(), test: true }));
    });
  });
  const send = (e) => {
    e.preventDefault();
    run(button, 'Checking', async () => {
      await ask('POST', path, values());
      await saved();
    });
  };
  return { send, end: [good, bad, h('div', { class: 'buttons' }, button, test)] };
}

const step = (...text) => h('li', {}, h('div', {}, ...text));

const FORMS = {
  telegram(app, saved) {
    const token = field({ type: 'password' });
    const code = h('div', { style: 'min-height: 64px' });
    ask('POST', 'telegram/code')
      .then((x) => code.replaceChildren(command(x.code)))
      .catch((e) => code.replaceChildren(h('p', { class: 'wrong-text' }, e.message)));
    const { send, end } = finish({
      values: () => ({ token: token.value }),
      path: 'telegram',
      sent: ({ who, bot }) => `Sent to ${who || 'you'} by @${bot}. If it arrived, press Save.`,
      saved,
    });
    return h(
      'form',
      { class: 'way-form', onsubmit: send },
      h(
        'ol',
        { class: 'steps' },
        step(
          'In Telegram, open ',
          h('b', { class: 'strong' }, '@BotFather'),
          ' and send /newbot. It asks for a name, then gives you a token. A bot you already have works too.',
        ),
        h(
          'li',
          {},
          h('div', {}, 'Open your bot, press Start, and send it this code. It shows that the chat is yours.'),
          code,
        ),
        h(
          'li',
          {},
          h('div', {}, 'Put the token here.'),
          h(
            'div',
            { class: 'form' },
            label(
              'Token',
              'It stays on your server, in a file that only root can open. It is never shown again.',
              token,
            ),
          ),
        ),
      ),
      end,
    );
  },

  discord(app, saved) {
    const address = field({
      type: 'password',
      'aria-label': 'Webhook address',
      placeholder: 'https://discord.com/api/webhooks/',
    });
    const { send, end } = finish({
      values: () => ({ address: address.value }),
      path: 'ways/discord',
      sent: () => 'Sent. If it is in the channel, press Save.',
      saved,
    });
    return h(
      'form',
      { class: 'way-form', onsubmit: send },
      h(
        'ol',
        { class: 'steps' },
        step('In Discord, open the settings of a channel, then Integrations, then Webhooks.'),
        step('Make a new webhook and press Copy Webhook URL.'),
        h(
          'li',
          {},
          h('div', {}, 'Paste it here.'),
          h(
            'div',
            { class: 'form' },
            address,
            h(
              'small',
              { class: 'small soft' },
              'Anyone who has it can write in that channel, so it is never shown again.',
            ),
          ),
        ),
      ),
      end,
    );
  },

  ntfy(app, saved) {
    const letters = 'abcdefghjkmnpqrstuvwxyz23456789-';
    const some = [...crypto.getRandomValues(new Uint8Array(15))].map((n) => letters[n % 31]).join('');
    const topic = 'porchlight-' + some.match(/.{5}/g).join('-');
    const server = field({ type: 'text', required: false, placeholder: 'https://ntfy.example.com', inputmode: 'url' });
    const token = field({ type: 'password', required: false });
    const own = h('div');
    const { opener } = openers(own, 'Use ntfy.sh');
    const mine = () =>
      h(
        'div',
        { class: 'form' },
        label('Address of your server', '', server),
        label('Access token', 'Only if your server needs one', token),
      );
    const { send, end } = finish({
      values: () => ({
        ntfy: { topic, server: server.isConnected ? server.value : '', token: token.isConnected ? token.value : '' },
      }),
      path: 'ways/ntfy',
      sent: () => 'Sent. If it arrived, press Save.',
      saved,
    });
    return h(
      'form',
      { class: 'way-form', onsubmit: send },
      h(
        'ol',
        { class: 'steps' },
        step('Install the ntfy app on your phone.'),
        h(
          'li',
          {},
          h('div', {}, 'In the app, press + and type this name.'),
          h(
            'div',
            {},
            command(topic),
            h(
              'p',
              { class: 'small soft', style: 'margin-top: 8px' },
              'Anyone who knows this name can read your messages, so keep it to yourself.',
            ),
          ),
        ),
        step('Press Send a test. If it arrives, press Save.'),
      ),
      h('div', { class: 'links' }, opener('I have my own ntfy server', mine)),
      own,
      end,
    );
  },

  email(app, saved) {
    const from = field({ type: 'email', autocomplete: 'email' });
    const password = field({ type: 'password', autocomplete: 'off', required: false });
    const to = field({ type: 'email', required: false, placeholder: 'The same address' });
    const server = field({ type: 'text', required: false, placeholder: 'smtp.example.com' });
    const user = field({ type: 'text', required: false, placeholder: 'The same address' });
    const more = h(
      'div',
      { class: 'form', hidden: true },
      label('Mail server', 'Your email provider shows it, often as SMTP', server),
      label('User name', 'Only if it is not your email address', user),
    );
    const { send, end } = finish({
      values: () => ({
        email: {
          from: from.value,
          password: password.value,
          to: to.value,
          server: more.hidden ? '' : server.value,
          user: more.hidden ? '' : user.value,
        },
      }),
      path: 'ways/email',
      sent: () => 'Sent. If it arrived, press Save. Look in spam too.',
      saved,
      onError: (e) => {
        if (e.status !== 422 || !more.hidden) return;
        more.hidden = false;
        server.focus();
      },
    });
    return h(
      'form',
      { class: 'way-form', onsubmit: send },
      h(
        'div',
        { class: 'form' },
        label('Your email address', '', from),
        label(
          'App password',
          'Not your normal password. For Gmail, you make one in your Google account, under App passwords.',
          password,
        ),
        label('Send to', '', to),
        more,
      ),
      end,
    );
  },
};

// The buttons under a message, and why there are none when another program took the bot.
function buttonsChoice(app, state) {
  const save = saver(
    app,
    async (change) => {
      await ask('PATCH', 'settings', change);
      await app.refresh();
    },
    () => app.state.settings,
  );
  const on = app.state.settings.alerts.buttons;
  const words =
    on && state.shared
      ? h(
          'span',
          { class: 'bad' },
          'No buttons, because another program uses this bot too. Give Porchlight its own bot.',
        )
      : 'Press "I know" or "Remind me" right in Telegram.';
  return h(
    'div',
    { class: 'way-more' },
    choice({
      name: 'Buttons under a message',
      help: words,
      field: toggle('Buttons under a message', on, (v, f) => save({ alerts: { buttons: v } }, f)),
    }),
  );
}

function row(app, page, way) {
  const [name, about, other] = WAYS[way];
  const state = app.state.ways[way];
  const saved = async () => {
    await app.refresh();
    page.back({ title: name + ' is connected', text: 'Your messages come there now' });
  };
  const manage = () => {
    const inner = h('div');
    const words = h('p', { class: 'small', role: 'status' });
    const test = h('button', { class: 'button', type: 'button' }, 'Send a test');
    test.addEventListener('click', async () => {
      test.disabled = true;
      words.className = 'small soft';
      words.textContent = 'Sending';
      try {
        await ask('POST', `ways/${way}/test`);
        words.textContent = way === 'email' ? 'Sent. Look in your email.' : `Sent. Look in ${name}.`;
      } catch (e) {
        words.className = 'small wrong-text';
        words.textContent = e.message;
      }
      test.disabled = false;
      await app.refresh();
    });
    const { opener } = openers(inner, 'Cancel', 'button');
    const another = () => page.open(other, `Now it is ${state.about || name}`, () => FORMS[way](app, saved));
    const last = connected(app.state).length === 1;
    const leave = async () => {
      const text = last
        ? 'Porchlight cannot tell you anything until you connect something again.'
        : 'Your other ways stay on.';
      if (!(await sure(`Disconnect ${name}?`, text, 'Disconnect'))) return;
      await ask('DELETE', 'ways/' + way);
      await app.refresh();
      page.back({ title: name + ' is disconnected' });
    };
    return h(
      'div',
      { class: 'way-form' },
      h(
        'div',
        { class: 'buttons' },
        test,
        way === 'ntfy' &&
          opener(
            'Show the name',
            async () =>
              h(
                'div',
                {},
                command((await ask('GET', 'ways/ntfy/name')).name),
                h('p', { class: 'small soft', style: 'margin-top: 8px' }, 'For another phone or tablet.'),
              ),
            'Close',
          ),
        h('button', { class: 'button', type: 'button', onclick: another }, other),
        h('button', { class: 'button', type: 'button', onclick: leave }, 'Disconnect'),
      ),
      words,
      inner,
      way === 'telegram' && buttonsChoice(app, state),
    );
  };
  const help = !state.connected
    ? about
    : [
        state.error
          ? h('span', { class: 'bad' }, state.error)
          : state.last
            ? 'Working. Last message ' + moment(state.last)
            : 'Working',
        state.about && h('span', { class: 'about-way' }, state.about),
      ];
  const open = () =>
    page.open(
      name,
      state.connected ? state.about : about,
      () => (state.connected ? manage() : FORMS[way](app, saved)),
      button,
    );
  const button = h(
    'button',
    { class: 'button way-button', type: 'button', onclick: open },
    state.connected ? 'Change' : 'Set up',
  );
  if (wanted === way) {
    wanted = '';
    if (!state.connected) requestAnimationFrame(open);
  }
  return choice({ name, help, field: button });
}

export function messagesPart(app) {
  const page = oneAtATime('Where they go');
  page.list.append(...Object.keys(WAYS).map((way) => row(app, page, way)));
  if (connected(app.state).length) page.list.append(watchRows(app));
  return page.el;
}
