// The drives of a server, each with its graphs and its own numbers.
import {
  ask,
  command,
  moment,
  fromHeat,
  h,
  heat,
  heatUnit,
  icon,
  isPhone,
  percent,
  toHeat,
  usedOf,
  kept,
  keepHere,
} from './ui.js';
import { PERCENTS, degrees, isMainDisk, overNow } from './limits.js';
import { choice, number, saver } from './rows.js';
import { tell } from './toast.js';
import { graphCard, peak } from './cards.js';
import { pinButton } from './pins.js';

const KIND = { nvme: 'NVMe SSD', ssd: 'SSD', hdd: 'Hard drive', storage: 'Storage in Proxmox' };

// Every drive has one row. Press it for its graphs and its own numbers.
const FEW = 5;

// What the drive says about itself. Never "healthy", because one in four dies without a sign.
function healthPart(t, d, health, again) {
  const v = health?.[d.id];
  if (!v || t.oldScript || t.noHealth || !(t.hasScript || t.kind === 'script')) return null;
  const said = h('small', { class: 'soft', role: 'status' });
  const check = h('button', { class: 'button', type: 'button' }, 'Check now');
  check.addEventListener('click', async () => {
    check.disabled = true;
    try {
      await ask('POST', `things/${t.id}/health`);
      said.textContent = 'It answers in a minute or two.';
      setTimeout(again, 90_000);
    } catch (e) {
      said.textContent = e.message;
    }
  });
  return h(
    'div',
    { class: 'part health' },
    h(
      'div',
      { class: 'health-top' },
      h(
        'span',
        {},
        h('span', { class: 'strong' }, 'Health'),
        h('span', { class: 'word' + (v.tone ? ' bad strong' : '') }, v.word),
        v.at && h('small', { class: 'soft' }, 'Checked ' + moment(v.at)),
      ),
      check,
    ),
    said,
    v.lines.length > 0 &&
      h(
        'ul',
        {},
        v.lines.map((line) => h('li', {}, line)),
      ),
    v.tool && command('apt install smartmontools'),
  );
}

export function drivesPart(app, t, data, range, { open, toggle, again, all, showAll, narrow, redraw }) {
  const limits = (d) => {
    const mine = t.ownDrives?.[d.id] || {};
    const a = app.state.settings.alerts;
    return {
      mine,
      normal: { heat: d.kind === 'hdd' ? a.heatHdd : a.heatNvme, disk: t.own.disk ?? a.disk },
      hot: mine.heat ?? (d.kind === 'hdd' ? a.heatHdd : a.heatNvme),
      full: mine.disk ?? t.own.disk ?? a.disk,
    };
  };
  // What needs you comes first, then the fullest.
  const score = (d) => {
    const { hot, full } = limits(d);
    const ill = data.health?.[d.id]?.tone ? 2000 : 0;
    return ill + (d.gone || d.heat > hot || d.disk > full ? 1000 : 0) + (d.disk ?? 0);
  };
  const list = (t.drives || []).toSorted((a, b) => score(b) - score(a));
  const rest = list.length > FEW + 1 && !all ? list.length : 0;
  const hint =
    t.oldScript || t.noHealth || (t.host && t.kind === 'proxmox' && !t.hasScript)
      ? h(
          'p',
          { class: 'small soft', style: 'margin: 8px 4px 0' },
          t.oldScript
            ? 'The script on this server is an old one. Run its command once more, and every drive gets a row here. '
            : t.noHealth
              ? 'Run the command of its script once more to see how healthy your drives are. '
              : 'With a small script, you also see each drive and its temperature. ',
          h('a', { href: `/thing/${t.id}/settings`, 'data-instead': !isPhone() }, 'Show the command'),
        )
      : null;
  if (!list.length && !hint) return [];
  return [
    h('h2', { class: 'section', style: 'margin-top: 28px' }, 'Drives'),
    list.length > 0 &&
      h(
        'div',
        { class: 'card rows' },
        list.slice(0, rest ? FEW : undefined).map((d) => {
          const { mine, normal, hot, full } = limits(d);
          if (d.gone) return goneDrive(t, d, again);
          const isOpen = open === d.id;
          return h(
            'div',
            { class: 'drive' + (isOpen ? ' is-open' : '') },
            h(
              'button',
              { type: 'button', 'aria-expanded': String(isOpen), 'data-key': d.id, onclick: () => toggle(d.id) },
              h(
                'span',
                {},
                h('span', { class: 'strong' }, d.name),
                h('small', {}, KIND[d.kind] || 'Drive'),
                !isOpen && data.health?.[d.id]?.tone && h('small', { class: 'bad strong' }, data.health[d.id].word),
              ),
              h(
                'span',
                { class: 'full' },
                d.disk === null
                  ? h('small', {}, 'Porchlight cannot see how full it is')
                  : [
                      percent(d.disk) + ' full',
                      h(
                        'div',
                        { class: 'meter' },
                        h('i', {
                          class: d.disk > full && 'high',
                          style: `width: ${Math.max(2, Math.min(100, d.disk))}%`,
                        }),
                      ),
                    ],
              ),
              h('span', { class: 'heat' + (d.heat > hot ? ' bad strong' : '') }, d.heat === null ? '' : heat(d.heat)),
              h('span', { class: 'turn' }, icon('next', 18)),
            ),
            isOpen && driveDetails(app, t, d, data, range, { hot, full, mine, normal, again, narrow, redraw }),
          );
        }),
        rest > 0 &&
          h(
            'div',
            { class: 'choice' },
            h('button', { class: 'link', type: 'button', onclick: showAll }, `Show all ${rest}`),
          ),
      ),
    hint,
  ];
}

function goneDrive(t, d, again) {
  return h(
    'div',
    { class: 'choice' },
    h(
      'span',
      { class: 'words' },
      h('span', { class: 'strong' }, d.name),
      h('small', { class: 'bad' }, 'Gone. The server does not see it any more.'),
    ),
    h(
      'button',
      {
        class: 'button',
        onclick: async () => {
          await ask('DELETE', `things/${t.id}/drives/${encodeURIComponent(d.id)}`);
          again();
          tell({ title: `${d.name} is off the list`, text: 'It comes back when you plug it in' });
        },
      },
      'I took it out',
    ),
  );
}

function driveDetails(app, t, d, data, range, { hot, full, mine, normal, again, narrow, redraw }) {
  const lines = data.drives?.[d.id] || {};
  const save = saver(
    app,
    async (change) => {
      const own = app.state.things.find((x) => x.id === t.id)?.ownDrives?.[d.id];
      await ask('PATCH', 'things/' + t.id, { ownDrives: { [d.id]: { ...own, ...change } } });
      await app.refresh();
    },
    () => app.state.things.find((x) => x.id === t.id)?.ownDrives?.[d.id],
    d.name,
  );
  const limit = (key, name, value, unit, show, read) =>
    choice({
      name,
      field: number(
        name,
        show(value),
        unit,
        async (v, f) => {
          // The normal number means: like all the others, also when that one changes.
          const mine = v === show(normal[key]) ? null : read(v);
          return (await save({ [key]: mine }, f)) && again();
        },
        key === 'heat' ? degrees() : PERCENTS,
      ),
      normal: show(value) !== show(normal[key]) && show(normal[key]) + (unit === '%' ? '' : ' ') + unit,
      over: !(key === 'disk' && isMainDisk(t, d)) && overNow(app.state, key, [{ t, d, v: d[key], limit: value }]),
    });
  const same = (v) => v;
  const card = (what, name, now, calm) =>
    lines[what] &&
    graphCard({
      what,
      name,
      now,
      calm,
      values: lines[what],
      t,
      data,
      range,
      height: narrow ? 150 : 120,
      pin: pinButton(app, what, [t.id + ':' + d.id], range),
    });
  const parts = [
    d.disk !== null && {
      what: 'disk',
      name: 'Space',
      now: percent(d.disk),
      show: () => [
        card('disk', 'Space', percent(d.disk), d.total ? usedOf(d.used, d.total) : ''),
        limit('disk', 'Tell me when it is fuller than', full, '%', same, same),
      ],
    },
    d.heat !== null && {
      what: 'heat',
      name: 'Temp',
      now: heat(d.heat),
      show: () => [
        card('heat', 'Temperature', heat(d.heat), lines.heat && peak('heat', lines.heat, data)),
        limit(
          'heat',
          'Tell me when it is hotter than',
          hot,
          heatUnit(),
          (v) => Math.round(toHeat(v)),
          (v) => Math.round(fromHeat(v)),
        ),
      ],
    },
  ].filter(Boolean);
  // Both graphs beside each other, or one at a time where there is no space.
  const tiles = narrow && parts.length > 1;
  const one = parts.find((p) => p.what === kept('drive-graph', ['disk', 'heat'], 'disk')) || parts[0];
  return h(
    'div',
    { class: 'drive-more' + (tiles ? ' one' : '') },
    healthPart(t, d, data.health, again),
    tiles &&
      h(
        'div',
        { class: 'tiles', role: 'group', 'aria-label': 'Which graph' },
        parts.map((p) =>
          h(
            'button',
            {
              type: 'button',
              'aria-pressed': String(p === one),
              'data-key': 'drive-' + p.what,
              onclick: () => {
                keepHere('drive-graph', p.what);
                redraw();
              },
            },
            h('span', {}, p.name),
            h('b', {}, p.now),
          ),
        ),
      ),
    (tiles ? [one] : parts).map((p) => h('div', { class: 'part' }, p.show())),
  );
}
