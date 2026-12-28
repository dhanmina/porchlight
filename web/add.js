import { h, icon, chevron, ask, ms, command, scriptCommand, fromProxmox } from './ui.js';
import { backLink } from './nav.js';
import { openers } from './rows.js';
import { containersPage } from './containers.js';

const WAYS = [
  ['app', 'apps', 'An app or website', 'Jellyfin, Home Assistant, example.com. Porchlight finds what is there.'],
  [
    'server',
    'server',
    'A Linux server',
    'Its CPU, memory, disk and heat. A Raspberry Pi, a VPS, or any computer with Linux.',
  ],
  ['proxmox', 'boxes', 'Containers and VMs from Proxmox', 'All of them at once, with CPU, memory and disk.'],
  [
    'containers',
    'boxes',
    'Docker containers',
    'On the server where Porchlight runs. You hear about it when one stops.',
  ],
  ['ping', 'device', 'A device', 'A router, camera, printer, Windows computer or NAS.'],
  ['dns', 'names', 'A DNS server', 'Like Pi-hole, AdGuard Home or your own. Checks that it finds names.'],
  ['port', 'port', 'A port', 'A database, SSH, a game server. Only checks if it is open.'],
];

export function addPage(app, way) {
  if (way === 'containers') return containersPage(app, true);
  const found = WAYS.find(([id]) => id === way);
  if (!found) {
    return {
      title: 'Add',
      el: h(
        'div',
        {},
        h('h1', { class: 'head' }, 'What do you want to watch?'),
        h(
          'nav',
          { class: 'ways', 'aria-label': 'What to watch' },
          WAYS.map(([id, shape, name, text]) =>
            h(
              'a',
              { class: 'pick', href: '/add/' + id },
              icon(shape, 26),
              h('span', {}, name, h('small', {}, text)),
              chevron(),
            ),
          ),
        ),
      ),
    };
  }
  const body = { app: findApps, proxmox, server: script }[way] || ((x) => single(x, way));
  return {
    title: found[2],
    name: 'Add',
    el: h('div', {}, backLink('/add', 'Add'), h('h1', { class: 'under-back' }, found[2]), body(app)),
  };
}

const label = (name, help, field) => h('label', {}, h('span', {}, name), help && h('small', {}, help), field);
const input = (props) =>
  h('input', { class: 'field', autocomplete: 'off', autocapitalize: 'none', spellcheck: 'false', ...props });

// runs does one thing at a time and shows what went wrong.
function runner(button, wrong) {
  return async (busy, work) => {
    const words = button.textContent;
    button.disabled = true;
    button.textContent = busy;
    wrong.textContent = '';
    try {
      await work();
    } catch (e) {
      wrong.textContent = e.message;
    }
    button.disabled = false;
    button.textContent = words;
  };
}

const ONE = {
  ping: ['Address', 'Like 192.168.1.1', ''],
  dns: ['Address', 'Like 192.168.1.2', ''],
  port: ['Address and port', 'Like 192.168.1.5:22', ''],
};

function hostOf(address) {
  try {
    return new URL(address.includes('://') ? address : 'http://' + address).hostname;
  } catch {
    return '';
  }
}
const isHome = (host) =>
  /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|127\.|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.)/.test(host) ||
  !host.includes('.') ||
  /\.(lan|local|home|internal|arpa|ts\.net)$/.test(host);

// A public website needs the internet. The server already knows what runs at home.
const parentFor = (kind, address, server) =>
  server || (kind === 'website' && hostOf(address) && !isHome(hostOf(address)) ? 'internet' : '');

// Nothing is chosen when nobody knows, so an app is never left alone by accident.
function runsOnField(app, value) {
  const hosts = app.state.things.filter((t) => t.server || t.kind === 'internet' || t.kind === 'ping');
  const field = h(
    'select',
    { class: 'field', style: 'max-width: 100%', value: value || '?', required: true },
    h('option', { value: '?', disabled: true }, 'Choose one'),
    hosts.map((t) => h('option', { value: t.id }, t.name)),
    h('option', { value: '' }, 'Not on any of these'),
  );
  return field;
}

// Says what "Not on any of these" means, right when it is chosen.
function alone(field, wrong, words = 'You get a separate message for each one.') {
  const text = h('p', { class: 'small soft', style: 'margin-top: -10px' });
  const look = () => {
    text.textContent = field.value === '' ? words : '';
    text.hidden = field.value !== '';
  };
  field.addEventListener('change', look);
  field.addEventListener('change', () => (wrong.textContent = ''));
  field.addEventListener('look', look);
  look();
  return text;
}

// nameIt asks what to call one thing and where it runs, and adds it.
function nameIt(app) {
  const name = input({ name: 'thing-title', maxlength: 80, autocapitalize: 'words' });
  const runsOn = runsOnField(app, '');
  const answer = h('p', { role: 'status' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  let typed = false;
  let chosen = false;
  name.addEventListener('input', () => (typed = name.value !== ''));
  runsOn.addEventListener('change', () => (chosen = true));
  const el = h(
    'div',
    { class: 'form', hidden: true },
    answer,
    label('Name', '', name),
    label('Runs on', 'If that one goes down, you hear only about that one.', runsOn),
    alone(runsOn, wrong, 'You get a separate message when this is down.'),
  );
  return {
    el,
    wrong,
    hide: () => (el.hidden = !(name.required = false)),
    // The name follows the address until you type your own.
    show({ ok, why, time, title, server, kind, address }) {
      answer.className = ok ? 'right-text' : 'wrong-text';
      answer.textContent = ok ? 'It works. It answered in ' + ms(time) + '.' : why + ' You can still add it.';
      if (!typed) name.value = title;
      if (!chosen) runsOn.value = parentFor(kind, address, server) || '?';
      runsOn.dispatchEvent(new Event('look'));
      el.hidden = false;
      name.required = true;
      name.focus();
      name.select();
    },
    async add(thing) {
      if (runsOn.value === '?') {
        runsOn.focus();
        throw new Error('Choose what it runs on first.');
      }
      const [id] = await ask('POST', 'things', [{ ...thing, name: name.value, runsOn: runsOn.value }]);
      await app.refresh();
      app.finished('/thing/' + id);
    },
  };
}

function single(app, kind) {
  const [title, help] = ONE[kind];
  const address = input({ required: true, name: 'address', inputmode: 'url' });
  const more = nameIt(app);
  const button = h('button', { class: 'button main' }, 'Next');
  const run = runner(button, more.wrong);
  let ready = false;
  address.addEventListener('input', () => {
    ready = false;
    more.hide();
    button.textContent = 'Next';
  });
  const send = async (e) => {
    e.preventDefault();
    if (ready) {
      await run('Adding', () => more.add({ kind, address: address.value }));
      return;
    }
    await run('Checking', async () => {
      const r = await ask('POST', 'try', { kind, address: address.value });
      address.value = r.address;
      const title = kind === 'dns' ? 'Pi-hole DNS' : hostOf(r.address) || r.address;
      more.show({ ...r, time: r.ms, title, kind });
      ready = true;
    });
    if (ready) button.textContent = 'Add';
  };
  setTimeout(() => address.focus());
  return h(
    'div',
    { class: 'card' },
    h(
      'form',
      { class: 'form', onsubmit: send },
      label(title, help, address),
      more.el,
      more.wrong,
      h('div', {}, button),
    ),
  );
}

// pickList is a list with ticks and one button for all of them.
function pickList(all, button) {
  // What is new comes first. The rest waits behind a button.
  const items = all.toSorted((a, b) => Number(!!a.have) - Number(!!b.have));
  const have = items.filter((x) => x.have && !x.minor).length;
  const hide = have > 0 && items.some((x) => !x.have && !x.minor);
  const boxes = items.map((x) =>
    h('input', {
      type: 'checkbox',
      class: 'tick',
      checked: !x.have && !x.later && !x.minor,
      disabled: x.have,
      onchange: () => count(),
    }),
  );
  const count = () => {
    const n = boxes.filter((b) => b.checked && !b.disabled).length;
    button.disabled = !n;
    button.textContent = n ? 'Add ' + n : items.every((x) => x.have || x.minor) ? 'Nothing new here' : 'Nothing chosen';
  };
  count();
  const known = h('div');
  const rows = (minor, old = null) =>
    items.map(
      (x, i) =>
        !!x.minor === minor &&
        (old === null || !!x.have === old) &&
        h(
          'label',
          { class: 'found' },
          boxes[i],
          h('span', {}, x.name, h('small', {}, x.have ? 'You already watch this' : x.text)),
        ),
    );
  return {
    el: h(
      'div',
      {},
      items.some((x) => !x.minor) && h('div', { class: 'card rows' }, hide ? rows(false, false) : rows(false)),
      hide && [
        openers(known).opener(`Show ${have} you already watch`, () =>
          h('div', { class: 'card rows' }, rows(false, true)),
        ),
        known,
      ],
      items.some((x) => x.minor) && [
        h('p', { class: 'small soft', style: 'margin: 20px 4px 8px' }, 'Also open, but you probably do not need these'),
        h('div', { class: 'card rows' }, rows(true)),
      ],
    ),
    chosen: () => items.filter((_, i) => boxes[i].checked && !boxes[i].disabled),
  };
}

// One box for everything with a page: a server lists its apps, and anything else is one app or website.
function findApps(app) {
  const result = h('div', { class: 'gap' });
  const more = nameIt(app);
  const address = input({ required: true, name: 'address', inputmode: 'url' });
  const button = h('button', { class: 'button main' }, 'Next');
  const run = runner(button, more.wrong);
  const servers = app.state.things.filter((t) => t.server && t.status === 'working' && t.at?.length);
  let one = null;

  const look = (text, name) =>
    run('Checking', async () => {
      one = null;
      more.hide();
      result.replaceChildren(
        h(
          'div',
          { class: 'card soft', role: 'status' },
          `Looking at ${name || text}. A server takes about 10 seconds.`,
        ),
      );
      let found;
      try {
        found = await ask('POST', 'look', { text });
      } finally {
        result.replaceChildren();
      }
      const old = found.one && app.state.things.find((t) => t.address === found.one.address);
      if (old) {
        result.replaceChildren(
          h(
            'div',
            { class: 'card notice' },
            h('span', {}, 'You already watch this. It is called ', h('b', { class: 'strong' }, old.name), '.'),
            h('a', { class: 'button', href: '/thing/' + old.id }, 'Open it'),
          ),
        );
      } else if (found.one) {
        one = found.one;
        address.value = one.address;
        more.show({ ...found, time: found.ms, title: one.name, kind: one.kind, address: one.address });
      } else {
        const known = app.state.things.find((t) => t.id === found.server);
        show({ apps: found.apps || [], server: found.server }, name || known?.name || text, known && !name);
      }
    }).then(() => {
      if (one) button.textContent = 'Add';
    });

  const show = ({ apps, server }, name, already) => {
    if (!apps.length) {
      result.replaceChildren(
        h(
          'div',
          { class: 'card' },
          h('p', { class: 'strong' }, `Nothing answered on ${name}.`),
          h(
            'p',
            { class: 'soft' },
            'The app may use a port that Porchlight does not know. Type it too, like 192.168.1.5:1234.',
          ),
        ),
      );
      return;
    }
    const have = new Set(app.state.things.map((t) => t.address));
    const add = h('button', { class: 'button main' });
    const list = pickList(
      apps.map((f) => ({ ...f, text: f.address, have: have.has(f.address) })),
      add,
    );
    const runsOn = runsOnField(app, server);
    const bad = h('p', { class: 'wrong-text', role: 'alert' });
    const save = runner(add, bad);
    add.addEventListener('click', () => {
      if (runsOn.value === '?') {
        bad.textContent = 'Choose the server first.';
        runsOn.focus();
        return;
      }
      save('Adding', async () => {
        await ask(
          'POST',
          'things',
          list
            .chosen()
            .map(({ name, kind, address, expect }) => ({ name, kind, address, expect, runsOn: runsOn.value })),
        );
        await app.refresh();
        app.finished('/');
      });
    });
    const question = h(
      'div',
      { class: 'form' },
      label('Which server is this?', 'If it goes down, you get one message for all of them.', runsOn),
      alone(runsOn, bad),
    );
    // When we know the server, there is no question. Only a way to change it.
    const known = app.state.things.find((t) => t.id === server);
    const other = h('div', { class: 'form' });
    const place = known
      ? h(
          'div',
          { class: 'form' },
          h(
            'p',
            {},
            'These are on ',
            h('b', { class: 'strong' }, known.name),
            '. If it goes down, you get one message. ',
            openers(other).opener('Change', () => question),
          ),
          other,
        )
      : question;
    result.replaceChildren(
      h('h2', { class: 'section' }, 'Found on ' + name),
      ...(already
        ? [
            h(
              'p',
              { class: 'soft', style: 'margin: -6px 0 12px' },
              'You already watch this server. These are the apps on it.',
            ),
          ]
        : []),
      list.el,
      h('div', { class: 'card gap form', style: 'max-width: none' }, place, bad, h('div', {}, add)),
    );
  };

  const chips = servers.map((t) =>
    h(
      'button',
      {
        class: 'chip',
        type: 'button',
        'aria-pressed': 'false',
        onclick: (e) => {
          if (button.disabled) return;
          address.value = '';
          const again = e.currentTarget.getAttribute('aria-pressed') === 'true';
          for (const c of chips) c.setAttribute('aria-pressed', String(c === e.currentTarget && !again));
          if (again) result.replaceChildren();
          else look(t.at[0], t.name);
        },
      },
      t.name,
    ),
  );
  address.addEventListener('input', () => {
    one = null;
    more.hide();
    result.replaceChildren();
    button.textContent = 'Next';
    for (const c of chips) c.setAttribute('aria-pressed', 'false');
  });
  const send = (e) => {
    e.preventDefault();
    if (!one) return look(address.value.trim());
    const { kind, address: at, expect } = one;
    return run('Adding', () => more.add({ kind, address: at, expect }));
  };
  if (!servers.length) setTimeout(() => address.focus());
  return h(
    'div',
    {},
    h(
      'div',
      { class: 'card' },
      servers.length > 0 && [
        h('p', { class: 'strong', style: 'margin-bottom: 12px' }, 'Apps on one of your servers'),
        h('div', { class: 'chips', style: 'margin-bottom: 26px' }, chips),
      ],
      h(
        'form',
        { class: 'form', onsubmit: send },
        label(
          servers.length ? 'Or type any address' : 'Address',
          'A server like 192.168.1.5, an app like 192.168.1.5:8096, or a website like example.com',
          address,
        ),
        more.el,
        more.wrong,
        h('div', {}, button),
      ),
    ),
    result,
  );
}

function proxmox(app) {
  const el = h('div');
  const connected = async () => {
    el.replaceChildren(h('p', { class: 'soft' }, 'Asking Proxmox what it has.'));
    try {
      const guests = await ask('GET', 'proxmox');
      const have = new Set(app.state.things.filter((t) => t.kind === 'proxmox').map((t) => t.address));
      const TYPE = { node: 'Proxmox host', lxc: 'Container', qemu: 'VM' };
      const add = h('button', { class: 'button main' });
      const list = pickList(
        guests.map((g) => ({
          ...g,
          have: have.has(g.ref),
          text:
            TYPE[g.type] +
            (g.type === 'node' ? '' : ' ' + g.ref.split('/')[1]) +
            (g.up ? '' : ', off now. You get no messages while it is off.'),
          later: !g.up,
        })),
        add,
      );
      const wrong = h('p', { class: 'wrong-text', role: 'alert' });
      const save = runner(add, wrong);
      add.addEventListener('click', () =>
        save('Adding', async () => {
          await ask('POST', 'things', list.chosen().map(fromProxmox));
          await app.refresh();
          app.finished('/');
        }),
      );
      el.replaceChildren(
        list.el,
        h(
          'p',
          { class: 'small soft', style: 'margin: 8px 4px 16px' },
          'A VM shows its disk only with the small script. You find it in the settings of that VM.',
        ),
        wrong,
        add,
      );
    } catch (e) {
      el.replaceChildren(
        h(
          'div',
          { class: 'card' },
          h('p', { class: 'wrong-text' }, e.message),
          h('div', { class: 'gap' }, h('button', { class: 'button', onclick: form }, 'Connect again')),
        ),
      );
    }
  };
  const form = () => {
    const address = input({ required: true, name: 'address', inputmode: 'url' });
    const user = input({ required: true, name: 'user', value: 'porchlight@pve!read' });
    const secret = input({ required: true, name: 'secret', type: 'password', autocomplete: 'new-password' });
    const wrong = h('p', { class: 'wrong-text', role: 'alert' });
    const good = h('p', { class: 'right-text', role: 'status' });
    const button = h('button', { class: 'button main' }, 'Save');
    const test = h('button', { class: 'button', type: 'button' }, 'Test it');
    const what = () => ({ address: address.value, user: user.value, secret: secret.value });
    const run = runner(button, wrong);
    const tryIt = runner(test, wrong);
    test.addEventListener('click', () => {
      good.textContent = '';
      if (!test.form.reportValidity()) return;
      tryIt('Testing', async () => {
        const { count } = await ask('POST', 'proxmox', { ...what(), test: true });
        good.textContent = `It works. Porchlight can see ${count} of your servers.`;
      });
    });
    el.replaceChildren(
      h(
        'div',
        { class: 'card' },
        h(
          'ol',
          { class: 'steps' },
          h(
            'li',
            {},
            h('div', {}, 'Make a key that can only look. Run this on your Proxmox host.'),
            command(
              'pveum user add porchlight@pve\npveum acl modify / --users porchlight@pve --roles PVEAuditor\npveum user token add porchlight@pve read --privsep 0',
            ),
          ),
          h(
            'li',
            {},
            h(
              'div',
              {},
              'It shows a table. Copy the text beside ',
              h('b', { class: 'strong' }, 'value'),
              '. Proxmox shows it only once.',
            ),
          ),
          h(
            'li',
            {},
            h('div', {}, 'Put it here.'),
            h(
              'form',
              {
                class: 'form',
                style: 'margin-top: 14px',
                onsubmit: (e) => {
                  e.preventDefault();
                  run('Testing', async () => {
                    await ask('POST', 'proxmox', what());
                    await app.refresh();
                    connected();
                  });
                },
              },
              label('Address of Proxmox', 'Like 192.168.1.10', address),
              label('Name of the key', '', user),
              label('The key', '', secret),
              good,
              wrong,
              h('div', { class: 'buttons' }, button, test),
            ),
          ),
        ),
      ),
    );
  };
  if (app.state.proxmox) connected();
  else form();
  return el;
}

function script(app) {
  const el = h('div');
  const name = input({ required: true, name: 'thing-title', maxlength: 80 });
  const about = input({ name: 'note', maxlength: 200, autocapitalize: 'sentences' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, 'Next');
  const run = runner(button, wrong);
  const next = (e) => {
    e.preventDefault();
    run('One moment', async () => {
      const [id] = await ask('POST', 'things', [{ kind: 'script', name: name.value, about: about.value }]);
      const { key } = await ask('POST', `things/${id}/script`);
      const waiting = h('p', { class: 'strong', role: 'status' }, 'Waiting for its first numbers.');
      el.replaceChildren(
        h(
          'div',
          { class: 'card' },
          h(
            'ol',
            { class: 'steps' },
            h(
              'li',
              {},
              h('div', {}, `Run this on ${name.value}, as root. It sends its numbers every minute.`),
              scriptCommand(key),
            ),
            h('li', {}, waiting),
          ),
        ),
      );
      const timer = setInterval(async () => {
        if (!el.isConnected) {
          clearInterval(timer);
          return;
        }
        await app.refresh();
        if (app.state?.things.find((t) => t.id === id)?.status === 'working') {
          clearInterval(timer);
          app.finished('/thing/' + id);
        }
      }, 3000);
    });
  };
  setTimeout(() => name.focus());
  el.append(
    h(
      'div',
      { class: 'card' },
      h(
        'form',
        { class: 'form', onsubmit: next },
        label('Name', '', name),
        label('Note', 'A few words under the name, like: movies and music. It can stay empty.', about),
        wrong,
        h('div', {}, button),
      ),
    ),
  );
  return el;
}
