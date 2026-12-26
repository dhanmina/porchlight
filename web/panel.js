// The settings of one server or website.
import { ask, fromHeat, h, heatUnit, icon, scriptCommand, sure, toHeat } from './ui.js';
import { AFTER, choice, line, number, saver, select, toggle, wordFor } from './rows.js';

const HAS_ADDRESS = ['website', 'port', 'ping', 'dns'];

// Every kind has the same groups in the same order. What it does not have is left out.
function group(title, ...rows) {
  const seen = rows.flat().filter(Boolean);
  return seen.length > 0 && h('div', { class: 'group' }, title && h('h3', {}, title), seen);
}

export function settingsPanel(app, id, panel, cleared, saving) {
  // The word "Saved" stays the same one when the panel is drawn again.
  saving ??= saver(async (change) => {
    await ask('PATCH', 'things/' + id, change);
    await app.refresh();
  });
  const t = app.state.things.find((x) => x.id === id);
  if (!t) return;
  const normal = app.state.settings.alerts;
  const { word, save } = saving;
  const again = () => settingsPanel(app, id, panel, cleared, saving);
  const text = (key, placeholder) =>
    h('input', {
      class: 'field',
      placeholder,
      value: t[key] || '',
      onchange: (e) => save({ [key]: e.target.value }, e.target),
    });
  // One limit. It follows the number for everything until it gets its own.
  const own = (key, name, help, unit, options) => {
    const show = (v) =>
      options ? wordFor(options, v) : key === 'heat' ? Math.round(toHeat(v)) + ' ' + unit : v + unit;
    const mine = t.own[key] ?? null;
    const value = mine ?? normal[key];
    const change = async (v, field) => {
      if (await save({ own: { [key]: v } }, field)) again();
    };
    const field = options
      ? select(name, options, value, change)
      : number(
          name,
          key === 'heat' ? Math.round(toHeat(value)) : value,
          unit,
          (v, f) => change(key === 'heat' ? Math.round(fromHeat(v)) : v, f),
          key === 'heat' ? 300 : 100,
        );
    return choice({
      name,
      help,
      field,
      note: mine !== null && mine !== normal[key] && 'Only for this one',
      back: 'Go back to ' + show(normal[key]),
      reset: () => change(null),
    });
  };
  const above = (thing) => {
    const seen = [];
    let x = thing;
    while (x?.runsOn && !seen.includes(x.runsOn)) {
      seen.push(x.runsOn);
      x = app.state.things.find((y) => y.id === x.runsOn);
    }
    return seen;
  };
  const hosts = app.state.things.filter(
    (x) =>
      x.id !== id &&
      !above(x).includes(id) &&
      (x.server || x.kind === 'internet' || x.kind === 'ping' || x.id === t.runsOn),
  );
  const parent = app.state.things.find((x) => x.id === t.runsOn);
  const expect = t.expect === 'any' ? 'any' : t.expect ? 'words' : '';
  const wordsRow = line({
    name: 'The words',
    field: h('input', {
      class: 'field',
      value: expect === 'words' ? t.expect : '',
      onchange: (e) => e.target.value.trim() && save({ expect: e.target.value.trim() }, e.target),
    }),
  });
  wordsRow.hidden = expect !== 'words';

  // It is one line, and grows with what you write.
  const fix = h(
    'textarea',
    {
      class: 'field',
      rows: 1,
      placeholder: 'Comes with the message',
      maxlength: 1000,
      oninput: () => grow(),
      onchange: () => save({ fix: fix.value }, fix),
    },
    t.fix || '',
  );
  const grow = () => {
    fix.style.height = '';
    if (fix.scrollHeight > fix.clientHeight) fix.style.height = fix.scrollHeight + 4 + 'px';
  };
  const place = panel.scrollTop;

  panel.replaceChildren(
    h(
      'div',
      { class: 'panel-top' },
      h('h2', {}, 'Settings for ' + t.name),
      h(
        'span',
        { class: 'buttons' },
        word,
        h('a', { class: 'square', href: '/thing/' + id, 'aria-label': 'Close', title: 'Close' }, icon('close', 20)),
      ),
    ),
    h(
      'div',
      {},
      group(
        '',
        line({ name: 'Name', field: text('name') }),
        line({ name: 'Note', field: text('about', 'If you want') }),
        HAS_ADDRESS.includes(t.kind) && line({ name: 'Address', field: text('address') }),
        t.kind !== 'internet' &&
          choice({
            name: 'Runs on',
            help: parent ? `If ${parent.name} is down, you get one message` : 'So one problem is one message',
            field: select(
              'Runs on',
              [['', 'Nothing'], ...hosts.map((x) => [x.id, x.name])],
              t.runsOn || '',
              async (v, f) => {
                if (await save({ runsOn: v }, f)) again();
              },
            ),
          }),
      ),
      group(
        'Alerts',
        t.kind === 'website' && [
          choice({
            name: 'It works when',
            field: select(
              'It works when',
              [
                ['', 'the page opens'],
                ['any', 'it answers at all'],
                ['words', 'it has my words'],
              ],
              expect,
              (v, f) => {
                wordsRow.hidden = v !== 'words';
                if (v !== 'words') save({ expect: v }, f);
                else wordsRow.querySelector('input').focus();
              },
            ),
          }),
          wordsRow,
        ],
        own('after', 'Tell me after it is down for', '', '', AFTER),
        t.server && [
          own('disk', 'Disk is above', '', '%'),
          own('memory', 'Memory is above', 'For 10 minutes', '%'),
          t.host && t.heat !== null && own('heat', 'CPU is hotter than', '', heatUnit()),
        ],
        t.kind !== 'internet' &&
          choice({
            name: 'Okay to be off',
            help: 'Never tell me when this is down',
            field: toggle('Okay to be off', !!t.okayOff, (v, f) => save({ okayOff: v }, f)),
          }),
        line({ name: 'How to fix it', field: fix }),
      ),
      group(
        'On the Overview',
        choice({
          name: 'Show it',
          field: toggle('Show it on the Overview', !t.hidden, (v, f) => save({ hidden: !v }, f)),
        }),
        ((t.drives || []).filter((d) => !d.gone).length > 1 || t.mainDrive) &&
          choice({
            name: 'Drive',
            help: 'Another one shows when it needs you',
            field: select(
              'Drive on the Overview',
              [['', 'The main one'], ...(t.drives || []).filter((d) => !d.gone).map((d) => [d.id, d.name])],
              t.mainDrive || '',
              (v, f) => save({ mainDrive: v }, f),
            ),
          }),
      ),
      t.server && group('Script', scriptRow(t)),
      group(
        'History',
        h(
          'div',
          { class: 'choice' },
          h(
            'button',
            {
              class: 'link',
              onclick: async () => {
                if (
                  !(await sure(
                    `Clear the history of ${t.name}?`,
                    'Its graphs, problems and "What happened" start again from now. Its settings stay. This cannot be undone.',
                    'Clear',
                  ))
                )
                  return;
                await ask('POST', `things/${id}/clear`);
                await app.refresh();
                cleared();
                saving.say('Cleared');
              },
            },
            'Clear history',
          ),
        ),
        t.kind !== 'internet' &&
          h(
            'div',
            { class: 'choice' },
            h(
              'button',
              {
                class: 'link bad',
                onclick: async () => {
                  if (
                    !(await sure(
                      `Remove ${t.name}?`,
                      'Its history goes too, and that cannot be undone. The server or website itself is not touched.',
                      'Remove',
                    ))
                  )
                    return;
                  await ask('DELETE', 'things/' + id);
                  await app.refresh();
                  app.go('/');
                },
              },
              'Remove from Porchlight',
            ),
          ),
      ),
    ),
  );
  requestAnimationFrame(grow);
  panel.scrollTop = place;
}

// Proxmox does not know temperatures or the disk of a VM, and other servers only talk through the script.
function scriptRow(t) {
  const isVM = t.kind === 'proxmox' && t.address.startsWith('qemu/');
  const needs = t.host || isVM;
  if (!needs && !t.hasScript) return null; // a container only sees the heat and drives of its host
  const place = h('div');
  const show = async () => {
    const { key } = await ask('POST', `things/${t.id}/script`);
    const small = (text) => h('p', { class: 'small soft gap' }, text);
    place.replaceChildren(
      ...(needs
        ? [small(`Run this on ${t.name}, as root. It sends the numbers every minute.`), scriptCommand(key)]
        : []),
      small('To stop sending, run this one.'),
      scriptCommand(key, 'remove'),
    );
  };
  const [title, text] = !needs
    ? ['The script', 'You do not need it on a container. Proxmox tells its numbers.']
    : isVM
      ? ['Disk', 'Proxmox does not tell how full the disk of a VM is. A small script on it can.']
      : t.kind === 'script'
        ? ['The script', t.oldScript ? 'It is an old one. Run the command again to see your drives.' : '']
        : [
            'Temperature and drives',
            t.oldScript
              ? 'The script is an old one. Run the command again to see your drives.'
              : t.hasScript
                ? 'They come from the script on this server.'
                : 'Proxmox does not tell them. A small script on the server can.',
          ];
  return h(
    'div',
    { class: 'choice tall' },
    h('span', { class: 'strong' }, title),
    text && h('small', { class: 'small soft', style: 'display: block' }, text),
    h(
      'div',
      {},
      h(
        'button',
        { class: 'link', type: 'button', onclick: show },
        t.hasScript || t.kind === 'script' ? 'Show the command' : 'Show me how',
      ),
    ),
    place,
  );
}
