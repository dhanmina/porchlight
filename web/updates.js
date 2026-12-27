// Settings, Updates: which version this is, and how to get a new one.
import { ask, command, getCommand, h, hourName, moment } from './ui.js';
import { choice, openers, select, toggle } from './rows.js';

const IMAGE = 'ghcr.io/dhanmina/porchlight';
const HOURS = Array.from({ length: 24 }, (_, n) => n);

const byHand = () =>
  h(
    'div',
    { class: 'way-form' },
    h('p', { class: 'strong' }, 'With Docker Compose'),
    h('p', { class: 'small soft' }, 'Run this in the folder of its compose.yml:'),
    command('docker compose pull && docker compose up -d'),
    h('p', { class: 'strong gap' }, 'With one command'),
    h('p', { class: 'small soft' }, 'Run this, and then the command that you installed it with:'),
    command(`docker pull ${IMAGE}\ndocker stop porchlight && docker rm porchlight`),
    h('p', { class: 'strong gap' }, 'On a NAS or in Portainer'),
    h('p', { class: 'small soft' }, 'Use its own button to update or recreate the container.'),
    h('p', { class: 'small gap' }, 'Your settings and history stay. This page loads the new version by itself.'),
  );

const setUp = async () => {
  const { key } = await ask('POST', 'updater/key');
  return h(
    'div',
    { class: 'way-form' },
    h(
      'p',
      { class: 'small soft' },
      'Run this once, as root, on the server where Porchlight runs. After that, one button is enough.',
    ),
    getCommand((get) => `${get} ${location.origin}/update.sh | sh -s install ${key}`),
    h(
      'p',
      { class: 'small soft', style: 'margin-top: 8px' },
      'It adds a small helper that can only update Porchlight. To stop it: porchlight-update remove',
    ),
  );
};

const busy = (u) =>
  h(
    'div',
    { class: 'update', role: 'status' },
    h('h3', {}, 'Updating to ' + u.busy),
    h(
      'p',
      { class: 'soft' },
      'This takes about a minute. Nothing is checked until it is back, and this page opens again by itself.',
    ),
  );

export function updatesPart(app, save, again) {
  const { update: u, version, settings } = app.state;
  if (u.busy) return busy(u);
  const place = h('div');
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const patch = async (change) => {
    if (await save(change)) again();
  };
  const press = (name, waiting, work, main) => {
    const button = h('button', { class: 'button' + (main ? ' main' : ''), type: 'button' }, name);
    button.addEventListener('click', async () => {
      button.disabled = true;
      button.textContent = waiting;
      wrong.textContent = '';
      try {
        await work();
        await app.refresh();
        again();
      } catch (e) {
        wrong.textContent = e.message;
        button.disabled = false;
        button.textContent = name;
      }
    });
    return button;
  };
  const on = u.helper === 'on';
  const start = () => ask('POST', 'update/now');
  const failed = u.ready && u.last && !u.last.ok && u.last.version === u.version && u.last;
  const skip = h(
    'button',
    { class: 'button', type: 'button', onclick: () => patch({ skip: u.version }) },
    'Skip this version',
  );

  const news = () =>
    h(
      'div',
      { class: 'update' },
      failed
        ? [
            h('h3', {}, `The update to ${u.version} did not work`),
            h('p', { class: 'soft' }, `${version} is running again, and nothing was lost. ${failed.why ?? ''}`),
          ]
        : [
            h('h3', {}, `Porchlight ${u.version} is ready`),
            h('p', { class: 'soft' }, `You have ${version}.`),
            u.news?.length > 0 &&
              h(
                'ul',
                {},
                u.news.map((line) => h('li', {}, line)),
              ),
          ],
      h(
        'div',
        { class: 'buttons' },
        on
          ? press(failed ? 'Try again' : 'Update now', 'Starting', start, !failed)
          : openers(place, 'Close', 'button').opener('Show me how', byHand),
        skip,
      ),
      wrong,
      place,
    );

  const skipped = settings.skip && settings.skip === u.version;
  const words = () => {
    if (settings.noUpdates || !u.can) return '';
    if (u.error) return u.error;
    if (!u.checked) return 'Not checked yet';
    return skipped
      ? `${u.version} is there too. You skipped it.`
      : 'This is the newest one. Checked ' + moment(u.checked);
  };
  const show = h('button', { class: 'button', type: 'button', onclick: () => patch({ skip: '' }) }, 'Show it');
  const look = press('Check now', 'Checking', () => ask('POST', 'update').catch(() => {}), false);

  // The helper: not there, there, or it stopped.
  const helperPlace = h('div');
  const { opener } = openers(helperPlace, 'Close', 'button');
  const helper = () =>
    on
      ? [
          choice({
            name: 'Update by itself',
            help: 'At night, when nothing is wrong',
            field: toggle('Update by itself', settings.autoUpdate, (autoUpdate) => patch({ autoUpdate })),
          }),
          settings.autoUpdate &&
            choice({
              name: 'At',
              field: select(
                'At',
                HOURS.map((n) => [n, hourName(n)]),
                settings.autoHour,
                (v, f) => save({ autoHour: v }, f),
              ),
            }),
        ]
      : [
          choice({
            name: 'Update from this page',
            help:
              u.helper === 'gone'
                ? `The helper on ${u.helperName || 'your server'} does not answer. Set it up again.`
                : 'One command, once. After that, a button is enough.',
            field: opener('Set up', setUp),
          }),
          helperPlace,
        ];

  return [
    u.ready
      ? news()
      : [
          choice({
            name: 'Porchlight ' + version,
            help: words(),
            field: !settings.noUpdates && u.can && (skipped ? show : look),
          }),
          wrong,
        ],
    !settings.noUpdates && u.can && helper(),
    choice({
      name: 'Look for new versions',
      help: 'Once a day. It asks GitHub, and sends nothing about you.',
      field: toggle('Look for new versions', !settings.noUpdates, (x) => patch({ noUpdates: !x })),
    }),
  ];
}

// When this changes, the page is drawn again, also while you only look at it.
export const updateMood = (s) => JSON.stringify([s.update.busy, s.update.helper, s.update.ready, s.update.last?.at]);
