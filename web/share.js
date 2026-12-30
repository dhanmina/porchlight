// The Porch window, a page to share: what others see, its link, and a note for them.
import { h, ask, command, counted, moment, sure } from './ui.js';
import { choice, oneAtATime, select, toggle } from './rows.js';
import { tell } from './toast.js';
import { MOST_LETTERS, qr } from './qr.js';

const GUIDE = 'https://github.com/dhanmina/porchlight#on-the-internet';
const WHEN_FINE = -1;

const linkOf = (share) => location.origin + '/status/' + share.link;

// An address that only works at home, like 192.168.1.5 or porchlight.lan.
const isHome = (host) =>
  !host.includes('.') ||
  /^(10\.|127\.|192\.168\.|169\.254\.|172\.(1[6-9]|2\d|3[01])\.|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.)/.test(host) ||
  /^\[?(::1|f[cd]|fe80)/i.test(host) ||
  /\.(lan|local|home|internal|home\.arpa|localdomain)$/.test(host);

// What a thing is there: ticked first, then websites and services. Servers and containers wait
// behind one press.
function rowsOf(app) {
  const picked = new Map(app.state.settings.share.things.map((x) => [x.id, x]));
  const all = app.state.things.filter((t) => t.kind !== 'internet');
  const first = all.filter((t) => picked.has(t.id) || (!t.server && t.kind !== 'container' && !t.hidden));
  return { picked, first, others: all.filter((t) => !first.includes(t)) };
}

export function sharePart(app, _save, again) {
  const { share, trying } = app.state.settings;
  if (!share) {
    const start = async () => {
      await ask('POST', 'share');
      await app.refresh();
      again();
    };
    return choice({
      name: 'Not set up',
      help: 'Only names and whether they work. No addresses, no numbers, and nobody can change anything.',
      field: h('button', { class: 'button main', type: 'button', onclick: start }, 'Set up'),
    });
  }
  const link = linkOf(share);
  const change = async (what) => {
    await ask('PATCH', 'share', what);
    await app.refresh();
  };
  const redraw = async (what, words) => {
    await change(what);
    again();
    tell(words);
  };
  const turn = async (on) => {
    const words = (v) => (v ? 'Others can open the page now' : 'Nobody can open the page now');
    await redraw(
      { on },
      {
        key: 'share',
        title: words(on),
        undo: async () => {
          await change({ on: !on });
          app.redraw();
          return words(!on);
        },
      },
    );
  };
  const look = (words) => h('a', { class: 'button', href: link, target: '_blank', rel: 'noopener' }, words);

  const top = share.on
    ? h(
        'div',
        { class: 'share-link' },
        link.length <= MOST_LETTERS && qr(link, 'QR code of the page'),
        h(
          'div',
          {},
          trying && h('p', { class: 'strong' }, 'It is off while you are only trying this Porchlight.'),
          command(link),
          isHome(location.hostname)
            ? h(
                'p',
                { class: 'small soft' },
                'It works for everybody on your Wi-Fi. For others, ',
                h('a', { href: GUIDE, target: '_blank', rel: 'noopener' }, 'put Porchlight on the internet'),
                '.',
              )
            : h(
                'p',
                { class: 'small soft' },
                'It works for everybody who has the link. When this server or its internet is down, nobody can open it.',
              ),
          h(
            'div',
            { class: 'buttons' },
            look('Open it'),
            h(
              'button',
              {
                class: 'button',
                type: 'button',
                onclick: async () => {
                  if (!(await sure('Make a new link?', 'The old one stops working for everybody.', 'New link', 'main')))
                    return;
                  await redraw(
                    { newLink: true },
                    { title: 'The page has a new link', text: 'The old one does not work any more' },
                  );
                },
              },
              'New link',
            ),
            h(
              'button',
              {
                class: 'button',
                type: 'button',
                onclick: () => turn(false),
              },
              'Turn off',
            ),
          ),
        ),
      )
    : h(
        'div',
        { class: 'share-start' },
        h('p', { class: 'soft' }, 'It is off, so only you can open it. Look at it first, then turn it on.'),
        h(
          'div',
          { class: 'buttons' },
          h(
            'button',
            {
              class: 'button main',
              type: 'button',
              onclick: () => turn(true),
            },
            'Turn on',
          ),
          look('See it first'),
        ),
      );

  const page = oneAtATime('Porch window');
  const open = (name, help, make) => (e) => page.open(name, help, make, e.currentTarget);
  const button = (words, press) => h('button', { class: 'button', type: 'button', onclick: press }, words);
  page.list.append(
    top,
    choice({
      name: 'What others see',
      help: `${counted(share.things.length, 'name', 'names')}, under the title "${share.title}"`,
      field: button(
        'Change',
        open('What others see', 'Everything that you change is saved right away.', () =>
          listPart(app, async (what, words) => {
            await change(what);
            tell({ key: words, title: words });
          }),
        ),
      ),
    }),
    ...(share.on
      ? [
          choice({
            name: 'Note',
            help: share.note ? h('span', {}, share.note, h('br'), untilWords(share)) : 'Tell others what is going on',
            field: share.note
              ? button('Remove it', () => redraw({ note: '' }, { title: 'The note is off the page' }))
              : button(
                  'Write one',
                  open('A note for others', 'It is at the top of the page.', () => noteForm(change, page.back)),
                ),
          }),
        ]
      : []),
  );
  return page.el;
}

const untilWords = ({ until }) =>
  until === WHEN_FINE
    ? 'It goes away when everything works again.'
    : until
      ? `It goes away on ${moment(until)}.`
      : 'It stays until you remove it.';

function listPart(app, change) {
  const { share } = app.state.settings;
  const { picked, first, others } = rowsOf(app);
  const send = (words) => change({ things: [...picked.values()] }, words);
  const row = (t) => {
    const on = picked.get(t.id);
    const name = h('input', {
      class: 'field',
      type: 'text',
      maxlength: 80,
      value: on?.name || t.name,
      'aria-label': `Name of ${t.name} for others`,
      onchange: async () => {
        const typed = name.value.trim();
        if (!typed) name.value = t.name;
        picked.set(t.id, { id: t.id, name: typed === t.name ? '' : typed });
        await send(`${t.name} is called "${typed || t.name}" there`);
      },
    });
    const line = h(
      'div',
      { class: 'choice shared' },
      on ? name : h('span', { class: 'strong' }, t.name),
      toggle('Show ' + t.name, Boolean(on), async (now) => {
        const before = new Map(picked);
        if (now) picked.set(t.id, { id: t.id, name: '' });
        else picked.delete(t.id);
        try {
          await send(now ? `Others see ${t.name} now` : `Others do not see ${t.name} any more`);
        } catch (e) {
          picked.clear();
          for (const [id, x] of before) picked.set(id, x);
          throw e;
        }
        const next = row(t);
        line.replaceWith(next);
        next.querySelector('.switch').focus();
      }),
    );
    return line;
  };
  const list = h('div', {}, first.map(row));
  const more =
    others.length > 0 &&
    h(
      'button',
      {
        class: 'link quiet',
        type: 'button',
        onclick: () => {
          list.append(...others.map(row));
          more.remove();
        },
      },
      `Show ${counted(others.length, 'server or container', 'servers and containers')} too`,
    );

  const title = h('input', {
    class: 'field',
    type: 'text',
    maxlength: 40,
    value: share.title,
    onchange: async () => {
      try {
        await change({ title: title.value }, `Title of the page: ${title.value.trim()}`);
      } catch (e) {
        title.value = share.title;
        throw e;
      }
    },
  });
  return [
    h('label', { class: 'field-wide' }, h('span', { class: 'strong' }, 'Title'), title),
    h('h3', { class: 'names-head' }, 'Names'),
    h('p', { class: 'soft small' }, 'You can give each one another name. Only others see it.'),
    list,
    more,
  ];
}

const UNTIL = [
  ['fine', 'When it works again'],
  ['day', 'After one day'],
  ['never', 'When I remove it'],
];

function noteForm(change, back, cancel) {
  let until = 'fine';
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const text = h('textarea', {
    class: 'field',
    rows: 2,
    maxlength: 200,
    required: true,
    'aria-label': 'Note',
    placeholder: 'Like: I am working on it, back at 5 PM',
  });
  const send = async (e) => {
    e.preventDefault();
    const at = { fine: WHEN_FINE, day: Math.round(Date.now() / 1000) + 86400, never: 0 }[until];
    try {
      await change({ note: text.value, until: at });
      back({ title: 'Your note is on the page' });
    } catch (err) {
      wrong.textContent = err.message;
    }
  };
  setTimeout(() => text.focus());
  return h(
    'form',
    { class: 'form', onsubmit: send },
    text,
    choice({
      name: 'It goes away',
      field: select('It goes away', UNTIL, until, (v) => {
        until = v;
      }),
    }),
    wrong,
    h(
      'div',
      { class: 'buttons' },
      h('button', { class: 'button main' }, 'Put it on the page'),
      cancel && h('button', { class: 'button', type: 'button', onclick: cancel }, 'Cancel'),
    ),
  );
}

// On the Overview, when something on the page is down and there is no note yet. The page draws
// itself again while somebody writes, so the form stays the same one.
export const noteOpen = {
  form: null,
  // Gives the box that you type in its focus back.
  typing() {
    const active = document.activeElement;
    const mine = active instanceof HTMLElement && this.form?.contains(active) && active;
    return () => mine && mine.isConnected && mine.focus({ preventScroll: true });
  },
};
export function noteHint(app) {
  const { settings, things } = app.state;
  const { share, trying } = settings;
  if (!share?.on || trying || share.note) return (noteOpen.form = null);
  const ids = share.things.map((x) => x.id);
  if (!noteOpen.form && !things.some((t) => t.status === 'down' && ids.includes(t.id))) return null;
  const close = () => {
    const box = noteOpen.form;
    noteOpen.form = null;
    box?.replaceWith(link);
  };
  const open = () => {
    const change = async (what) => {
      await ask('PATCH', 'share', what);
      noteOpen.form = null;
      await app.refresh();
    };
    noteOpen.form = h(
      'div',
      { class: 'card note-here' },
      h('h2', {}, 'A note for others'),
      h('p', { class: 'soft' }, 'It is at the top of the page that you share.'),
      noteForm(change, tell, close),
    );
    link.replaceWith(noteOpen.form);
  };
  const link = h(
    'button',
    { class: 'link quiet note-hint', type: 'button', onclick: open },
    'Write a note on the page that you share',
  );
  return noteOpen.form ?? link;
}

// In the settings of one thing.
export function shareSwitch(app, t) {
  const { share } = app.state.settings;
  if (!share || t.kind === 'internet') return null;
  return choice({
    name: 'On the Porch window',
    help: share.on ? 'Others see its name and if it works' : 'The page is off now',
    field: toggle(
      'On the Porch window',
      share.things.some((x) => x.id === t.id),
      async (on) => {
        const things = app.state.settings.share.things.filter((x) => x.id !== t.id);
        await ask('PATCH', 'share', { things: on ? [...things, { id: t.id }] : things });
        await app.refresh();
        tell({ key: 'share ' + t.id, title: on ? `Others see ${t.name} now` : `Others do not see ${t.name} any more` });
      },
    ),
  });
}
