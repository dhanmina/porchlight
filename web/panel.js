// The settings of one server or website.
import { ask, fromHeat, h, heatUnit, icon, isPhone, scriptCommand, sure, toHeat, span } from './ui.js';
import { tabNow } from './nav.js';
import {
  AFTER,
  choice,
  line,
  number,
  openers,
  roomForCards,
  sameWidth,
  saver,
  select,
  toggle,
  wordFor,
} from './rows.js';
import { PERCENTS, degrees, overNow } from './limits.js';
import { shareSwitch } from './share.js';
import { tell } from './toast.js';
import { hide } from './settings.js';

const HAS_ADDRESS = ['website', 'port', 'ping', 'dns'];

// Every kind has the same groups in the same order. What it does not have is left out.
function group(title, ...rows) {
  const seen = rows.flat().filter(Boolean);
  return (
    seen.length > 0 && h('div', { class: 'group' }, title && h('h3', { 'aria-level': isPhone() ? 2 : 3 }, title), seen)
  );
}

export function settingsPanel(app, id, panel, cleared) {
  const save = saver(
    app,
    async (change) => {
      await ask('PATCH', 'things/' + id, change);
      await app.refresh();
    },
    () => app.state.things.find((x) => x.id === id),
    app.state.things.find((x) => x.id === id)?.name,
  );
  const t = app.state.things.find((x) => x.id === id);
  if (!t) return;
  const normal = app.state.settings.alerts;
  const again = () => settingsPanel(app, id, panel, cleared);
  const text = (key, placeholder) =>
    h('input', {
      class: 'field',
      placeholder,
      value: t[key] || '',
      'data-was': t[key] || '',
      onchange: async (e) => {
        const ok = await save({ [key]: e.target.value }, e.target);
        const now = app.state.things.find((x) => x.id === id);
        if (ok && key === 'name' && now) panel.querySelector('h2').textContent = 'Settings for ' + now.name;
      },
    });
  // One limit. It follows the number for everything until it gets its own.
  const own = (key, name, help, unit, options) => {
    const show = (v) =>
      options ? wordFor(options, v) : key === 'heat' ? Math.round(toHeat(v)) + ' ' + unit : v + unit;
    const mine = t.own[key] ?? null;
    const value = mine ?? normal[key];
    const change = async (v, field) => {
      // The normal one means: like all the others, also when that one changes.
      return (await save({ own: { [key]: v === normal[key] ? null : v } }, field)) && again();
    };
    const field = options
      ? select(name, options, value, change)
      : number(
          name,
          key === 'heat' ? Math.round(toHeat(value)) : value,
          unit,
          (v, f) => change(key === 'heat' ? Math.round(fromHeat(v)) : v, f),
          key === 'heat' ? degrees() : PERCENTS,
        );
    return choice({
      name,
      help,
      field,
      normal: value !== normal[key] && show(normal[key]),
      over: !options && overNow(app.state, key, [{ t, v: t[key], limit: value }]),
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
    name: 'Words to look for',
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
      placeholder: 'Like: restart it, then open its page',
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
      h('h2', { 'aria-level': isPhone() ? 1 : 2 }, 'Settings for ' + t.name),
      h(
        'span',
        { class: 'buttons' },
        h(
          'a',
          {
            class: 'square',
            href: '/thing/' + id,
            'data-back': isPhone() && '/thing/' + id,
            'data-instead': true,
            'aria-label': 'Close',
            title: 'Close',
          },
          icon('close', 20),
        ),
      ),
    ),
    h(
      'div',
      {},
      group(
        '',
        line({ name: 'Name', field: text('name') }),
        line({ name: 'Note', field: text('about', 'Like: movies and music') }),
        HAS_ADDRESS.includes(t.kind) && line({ name: 'Address', field: text('address') }),
        t.kind !== 'internet' &&
          choice({
            name: 'Runs on',
            help: parent
              ? `If ${parent.name} goes down, you hear only about ${parent.name}`
              : 'The server it is on, if there is one',
            field: select(
              'Runs on',
              [['', 'Nothing'], ...hosts.map((x) => [x.id, x.name])],
              t.runsOn || '',
              async (v, f) => {
                return (await save({ runsOn: v }, f)) && again();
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
                ['any', 'anything answers'],
                ['words', 'my words are on it'],
              ],
              expect,
              (v, f) => {
                wordsRow.hidden = v !== 'words';
                if (v !== 'words') return save({ expect: v }, f);
                wordsRow.querySelector('input').focus();
              },
            ),
          }),
          wordsRow,
        ],
        own('after', 'Tell me after it is down for', '', '', AFTER),
        t.server && [
          own('disk', 'Disk is above', '', '%'),
          own('memory', 'Memory is above', 'For longer than 10 minutes', '%'),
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
        'Where it shows',
        choice({
          name: 'On the Overview',
          field: toggle('Show it on the Overview', !t.hidden, (v) => hide(app, t, !v)),
        }),
        shareSwitch(app, t),
        ((t.drives || []).filter((d) => !d.gone).length > 1 || t.mainDrive) &&
          choice({
            name: 'Drive on the Overview',
            help: 'Another drive takes its place when it is almost full or too hot',
            field: select(
              'Drive on the Overview',
              [['', 'The main one'], ...(t.drives || []).filter((d) => !d.gone).map((d) => [d.id, d.name])],
              t.mainDrive || '',
              (v, f) => save({ mainDrive: v }, f),
            ),
          }),
      ),
      t.server && group('Script', scriptRow(app, t)),
      group(
        'Delete',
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
                tell({ title: `The history of ${t.name} is cleared`, text: 'It starts again now' });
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
                  app.finished(tabNow());
                  tell({ title: `${t.name} is not in Porchlight any more` });
                },
              },
              'Remove from Porchlight',
            ),
          ),
      ),
    ),
  );
  requestAnimationFrame(grow);
  sameWidth(panel);
  requestAnimationFrame(() => roomForCards(panel));
  panel.scrollTop = place;
}

// Proxmox does not know temperatures or the disk of a VM, and other servers only talk through the script.
function scriptRow(app, t) {
  const isVM = t.kind === 'proxmox' && t.address.startsWith('qemu/');
  const needs = t.host || isVM;
  const has = t.hasScript || t.kind === 'script';
  if (!needs && !has) return null; // a container only sees the heat and drives of its host
  const place = h('div');
  const { opener: show } = openers(place);
  const link = (name, what, text) =>
    show(name, async () => {
      const { key } = await ask('POST', `things/${t.id}/script`);
      return [h('p', { class: 'small soft' }, text), scriptCommand(key, what)];
    });
  const add = `Run this on ${t.name}, as root. It sends the numbers every minute.`;
  const gives = isVM
    ? 'how full its disk is'
    : t.kind === 'script'
      ? 'anything about it'
      : 'its temperature and drives';

  const state = h('small', { class: 'small soft', style: 'display: block' });
  const tell = () => {
    const now = app.state.things.find((x) => x.id === t.id);
    if (!now) return;
    const age = now.reported ? app.state.now + (Date.now() - app.state.got) / 1000 - now.reported : 0;
    if (!needs) state.textContent = 'A container does not need it. Proxmox tells its numbers.';
    else if (!has) state.textContent = `Proxmox does not tell ${gives}. A small script on the server can.`;
    else if (!now.reported) state.textContent = 'No numbers from the script yet.';
    else if (age > 180) state.textContent = `It stopped sending ${span(age)} ago.`;
    else if (now.oldScript) state.textContent = 'It works, but it is an old one. Update it to see your drives.';
    else if (now.noHealth) state.textContent = 'It works. Update it to see how healthy your drives are too.';
    else state.textContent = `It works. Last numbers ${span(age)} ago.`;
  };
  tell();
  const tick = setInterval(() => (state.isConnected ? tell() : clearInterval(tick)), 1000);
  return h(
    'div',
    { class: 'choice tall' },
    h('span', { class: 'strong' }, isVM ? 'Disk' : t.kind === 'script' ? 'All its numbers' : 'Temperature and drives'),
    state,
    h(
      'div',
      { class: 'links' },
      !has && link('Show me how', 'install', add),
      has && needs && !t.reported && link('Show the command', 'install', add),
      has &&
        needs &&
        t.reported &&
        link('Update it', 'install', `Run this on ${t.name}, as root. It puts the new script in place of the old one.`),
      has &&
        link(
          'Remove it',
          'remove',
          `Run this on ${t.name}, as root. Porchlight will not know ${gives} any more. Nothing else changes on the server.`,
        ),
    ),
    place,
  );
}
