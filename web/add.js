import { h, icon, chevron, ask, ms, command } from './ui.js';

const WAYS = [
  ['apps', 'apps', 'Find apps on a server', 'Jellyfin, Home Assistant, Plex and others. Porchlight looks for them.'],
  ['proxmox', 'boxes', 'Containers and VMs from Proxmox', 'All of them at once, with CPU, memory and disk.'],
  ['server', 'server', 'Another Linux server', 'A Raspberry Pi, a VPS, a VM, or any computer with Linux.'],
  ['website', 'web', 'A website or web app', 'Anything you can open in a browser.'],
  ['ping', 'device', 'A device', 'A router, camera, printer, Windows computer or NAS.'],
  ['dns', 'names', 'Pi-hole or another DNS server', 'Porchlight asks it a real question.'],
  ['port', 'port', 'A port', 'A database, SSH, a game server. Only checks if it is open.'],
];

export function addPage(app, way) {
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
          { class: 'ways' },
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
  const body = { apps: findApps, proxmox, server: script }[way] || ((x) => single(x, way));
  return {
    title: found[2],
    el: h(
      'div',
      {},
      h('a', { class: 'back', href: '/add' }, icon('back', 20), 'Add'),
      h('h1', { class: 'under-back' }, found[2]),
      body(app),
    ),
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
  website: ['Address', 'Like 192.168.1.5:8096 or example.com', 'url'],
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

// A public website needs the internet. Something on the same address as a server runs on that server.
function parentFor(app, kind, address) {
  const host = hostOf(address);
  const twin = app.state.things.find(
    (t) => !t.server && t.address && hostOf(t.address) === host && t.runsOn && t.runsOn !== 'internet',
  );
  if (twin) return twin.runsOn;
  return kind === 'website' && host && !isHome(host) ? 'internet' : '';
}

function runsOnField(app, value) {
  const hosts = app.state.things.filter((t) => t.server || t.kind === 'internet' || t.kind === 'ping');
  const field = h(
    'select',
    { class: 'field', style: 'max-width: 100%', value },
    h('option', { value: '' }, 'I do not know'),
    hosts.map((t) => h('option', { value: t.id }, t.name)),
  );
  return field;
}

function single(app, kind) {
  const [title, help] = ONE[kind];
  const address = input({ required: true, name: 'address', inputmode: 'url', placeholder: '' });
  const name = input({ name: 'name', maxlength: 80, autocapitalize: 'words' }); // required once it shows
  const runsOn = runsOnField(app, '');
  let chosen = false;
  runsOn.addEventListener('change', () => {
    chosen = true;
  });
  const answer = h('p', { role: 'status' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, 'Try it');
  const more = h(
    'div',
    { class: 'form', hidden: true },
    answer,
    label('Name', '', name),
    label('Runs on', 'If that is down, you get one message, not two.', runsOn),
  );
  const run = runner(button, wrong);
  let tried = '';
  address.addEventListener('input', () => {
    if (address.value !== tried) {
      more.hidden = true;
      name.required = false;
      button.textContent = 'Try it';
    }
  });
  const send = async (e) => {
    e.preventDefault();
    if (!more.hidden) {
      await run('Adding', async () => {
        const [id] = await ask('POST', 'things', [
          { kind, address: address.value, name: name.value, runsOn: runsOn.value },
        ]);
        await app.refresh();
        app.go('/thing/' + id);
      });
      return;
    }
    await run('Trying', async () => {
      const r = await ask('POST', 'try', { kind, address: address.value });
      address.value = tried = r.address;
      answer.className = r.ok ? 'right-text' : 'wrong-text';
      answer.textContent = r.ok ? 'It works. It answered in ' + ms(r.ms) + '.' : r.why + ' You can still add it.';
      if (!name.value) name.value = r.title || (kind === 'dns' ? 'Pi-hole' : hostOf(r.address) || r.address);
      if (!chosen) runsOn.value = parentFor(app, kind, r.address);
      more.hidden = false;
      name.required = true;
    });
    if (!more.hidden) {
      button.textContent = 'Add';
      name.focus();
      name.select();
    }
  };
  setTimeout(() => address.focus());
  return h(
    'div',
    { class: 'card' },
    h('form', { class: 'form', onsubmit: send }, label(title, help, address), more, wrong, h('div', {}, button)),
  );
}

// pickList is a list with ticks and one button for all of them.
function pickList(items, button) {
  const boxes = items.map((x) =>
    h('input', {
      type: 'checkbox',
      class: 'tick',
      checked: !x.have && !x.later,
      disabled: x.have,
      onchange: () => count(),
    }),
  );
  const count = () => {
    const n = boxes.filter((b) => b.checked && !b.disabled).length;
    button.disabled = !n;
    button.textContent = n ? 'Add ' + n : 'Nothing chosen';
  };
  count();
  return {
    el: h(
      'div',
      { class: 'card rows' },
      items.map((x, i) =>
        h(
          'label',
          { class: 'found' },
          boxes[i],
          h('span', {}, x.name, h('small', {}, x.have ? 'You already watch this' : x.text)),
        ),
      ),
    ),
    chosen: () => items.filter((_, i) => boxes[i].checked && !boxes[i].disabled),
  };
}

function findApps(app) {
  const host = input({ required: true, name: 'host', inputmode: 'url' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, 'Look for apps');
  const result = h('div', { class: 'gap' });
  const run = runner(button, wrong);
  const look = (e) => {
    e.preventDefault();
    result.replaceChildren();
    run('Looking, about 10 seconds', async () => {
      const found = await ask('POST', 'find', { host: host.value });
      if (!found.length) {
        result.replaceChildren(
          h(
            'div',
            { class: 'card' },
            h('p', { class: 'strong' }, 'Nothing answered there.'),
            h('p', { class: 'soft' }, 'The app may use a different port. Add it as a website or a port instead.'),
          ),
        );
        return;
      }
      const have = new Set(app.state.things.map((t) => t.address));
      const add = h('button', { class: 'button main' });
      const list = pickList(
        found.map((f) => ({ ...f, text: f.address, have: have.has(f.address) })),
        add,
      );
      const runsOn = runsOnField(app, parentFor(app, 'port', host.value));
      const bad = h('p', { class: 'wrong-text', role: 'alert' });
      const save = runner(add, bad);
      add.addEventListener('click', () =>
        save('Adding', async () => {
          await ask(
            'POST',
            'things',
            list.chosen().map(({ name, kind, address }) => ({ name, kind, address, runsOn: runsOn.value })),
          );
          await app.refresh();
          app.go('/');
        }),
      );
      result.replaceChildren(
        h('h2', { class: 'section' }, 'Found on ' + host.value),
        list.el,
        h(
          'div',
          { class: 'card gap form', style: 'max-width: none' },
          label('Which server is this?', 'If it goes down, you get one message for all of them.', runsOn),
          bad,
          h('div', {}, add),
        ),
      );
    });
  };
  setTimeout(() => host.focus());
  return h(
    'div',
    {},
    h(
      'div',
      { class: 'card' },
      h(
        'form',
        { class: 'form', onsubmit: look },
        label('Address of the server', 'Like 192.168.1.5. Only look at your own servers.', host),
        wrong,
        h('div', {}, button),
      ),
    ),
    result,
  );
}

function proxmox(app) {
  const el = h('div');
  const connected = async () => {
    el.replaceChildren(h('p', { class: 'soft' }, 'Asking Proxmox what it has…'));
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
            (g.up ? '' : ', turned off now. That will be okay.'),
          later: !g.up,
        })),
        add,
      );
      const wrong = h('p', { class: 'wrong-text', role: 'alert' });
      const save = runner(add, wrong);
      add.addEventListener('click', () =>
        save('Adding', async () => {
          await ask(
            'POST',
            'things',
            list.chosen().map((g) => ({
              name: g.name || g.ref,
              kind: 'proxmox',
              address: g.ref,
              okayOff: !g.up,
              runsOn: g.type === 'node' ? '' : 'node/' + g.node,
            })),
          );
          await app.refresh();
          app.go('/');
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
    const button = h('button', { class: 'button main' }, 'Connect');
    const run = runner(button, wrong);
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
                  run('Connecting', async () => {
                    await ask('POST', 'proxmox', { address: address.value, user: user.value, secret: secret.value });
                    await app.refresh();
                    connected();
                  });
                },
              },
              label('Address of Proxmox', 'Like 192.168.1.10', address),
              label('Name of the key', '', user),
              label('The key', '', secret),
              wrong,
              h('div', {}, button),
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
  const name = input({ required: true, name: 'name', maxlength: 80 });
  const about = input({ name: 'about', maxlength: 200, autocapitalize: 'sentences' });
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const button = h('button', { class: 'button main' }, 'Next');
  const run = runner(button, wrong);
  const next = (e) => {
    e.preventDefault();
    run('One moment', async () => {
      const [id] = await ask('POST', 'things', [{ kind: 'script', name: name.value, about: about.value }]);
      const { key } = await ask('POST', `things/${id}/script`);
      const waiting = h('p', { class: 'strong', role: 'status' }, 'Waiting for its first numbers…');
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
              command(`curl -fsS ${location.origin}/script/${key} | sh -s install`),
              h('p', { class: 'small soft', style: 'margin-top: 8px' }, 'No curl? Use wget -qO- instead of curl -fsS.'),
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
          app.go('/thing/' + id);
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
        label('What it is for', 'If you want', about),
        wrong,
        h('div', {}, button),
      ),
    ),
  );
  return el;
}
