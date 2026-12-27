// Settings, Updates: which version this is, and how to get a new one.
import { ask, command, h, moment } from './ui.js';
import { choice, openers, toggle } from './rows.js';

const IMAGE = 'ghcr.io/dhanmina/porchlight';

const how = () =>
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

export function updatesPart(app, save, again) {
  const { update: u, version, settings } = app.state;
  const place = h('div');
  const patch = async (change) => {
    if (await save(change)) again();
  };
  const skipped = settings.skip && settings.skip === u.version;
  const words =
    settings.noUpdates || !u.can
      ? ''
      : u.error
        ? u.error
        : u.checked
          ? skipped
            ? `${u.version} is there too. You skipped it.`
            : 'This is the newest one. Checked ' + moment(u.checked)
          : 'Not checked yet';
  const look = h('button', { class: 'button', type: 'button' }, 'Check now');
  look.addEventListener('click', async () => {
    look.disabled = true;
    look.textContent = 'Checking';
    await ask('POST', 'update').catch(() => {});
    await app.refresh();
    again();
  });
  const show = h('button', { class: 'button', type: 'button', onclick: () => patch({ skip: '' }) }, 'Show it');
  return [
    u.ready
      ? h(
          'div',
          { class: 'update' },
          h('h3', {}, `Porchlight ${u.version} is ready`),
          h('p', { class: 'soft' }, `You have ${version}.`),
          u.news?.length > 0 &&
            h(
              'ul',
              {},
              u.news.map((line) => h('li', {}, line)),
            ),
          h(
            'div',
            { class: 'buttons' },
            openers(place, 'Close', 'button').opener('Show me how', how),
            h(
              'button',
              { class: 'button', type: 'button', onclick: () => patch({ skip: u.version }) },
              'Skip this version',
            ),
          ),
          place,
        )
      : choice({
          name: 'Porchlight ' + version,
          help: words,
          field: !settings.noUpdates && u.can && (skipped ? show : look),
        }),
    choice({
      name: 'Look for new versions',
      help: 'Once a day. It asks GitHub, and sends nothing about you.',
      field: toggle('Look for new versions', !settings.noUpdates, (on) => patch({ noUpdates: !on })),
    }),
  ];
}
