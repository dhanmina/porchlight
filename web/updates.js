// Settings, Updates: which version this is, and how to get a new one.
import { ask, h, hourName, moment } from './ui.js';
import { choice, select, toggle } from './rows.js';

const HOURS = Array.from({ length: 24 }, (_, n) => n);

// Someone who installed Porchlight without its helper updates it the same way.
const byHand = () =>
  h(
    'p',
    { class: 'small soft gap' },
    'To update, install it again. Your settings and history stay. ',
    h(
      'a',
      { href: 'https://github.com/dhanmina/porchlight#install', target: '_blank', rel: 'noopener' },
      'How to install it',
    ),
  );

// A line in NEWS.md is "What you can do now: why it helps, and where it is."
const newsList = (news) =>
  h(
    'ul',
    { class: 'news' },
    news.map((line) => {
      const [title, ...rest] = line.split(': ');
      return h(
        'li',
        {},
        h('span', { class: 'strong' }, title),
        rest.length > 0 && h('span', { class: 'small soft' }, rest.join(': ')),
      );
    }),
  );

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
            u.news?.length > 0 && newsList(u.news),
          ],
      !on && byHand(),
      h(
        'div',
        { class: 'buttons' },
        on && press(failed ? 'Try again' : 'Update now', 'Starting', start, !failed),
        skip,
      ),
      wrong,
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

  const night = () => [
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
  ];

  const day = 86_400_000;
  const itself =
    !u.ready && u.last?.ok && u.last.auto && u.last.version === version && Date.now() - u.last.at * 1000 < day;
  return [
    itself &&
      h(
        'div',
        { class: 'update' },
        h('h3', {}, 'Porchlight updated itself to ' + version),
        h('p', { class: 'soft' }, `It was ${u.last.from}.`),
        u.last.news?.length > 0 && newsList(u.last.news),
      ),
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
    !settings.noUpdates && u.can && on && night(),
    choice({
      name: 'Look for new versions',
      help: 'Once a day. It asks GitHub, and sends nothing about you.',
      field: toggle('Look for new versions', !settings.noUpdates, (x) => patch({ noUpdates: !x })),
    }),
  ];
}

// When this changes, the page is drawn again, also while you only look at it.
export const updateMood = (s) => JSON.stringify([s.update.busy, s.update.helper, s.update.ready, s.update.last?.at]);
