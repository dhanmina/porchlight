// Settings, Updates: which version this is, and how to get a new one.
import { ask, command, h, icon, hourName, moment } from './ui.js';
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

// A line in NEWS.md is "What you can do now: why it helps, and where it is." The ones with
// "Fixed: " in front were wrong before. A long list shows the first ones, and how many are left.
const FIXED = 'Fixed: ';
const MOST = 10;
let allNews = false;

function newsList(news) {
  const line = (text) => {
    const [title, ...rest] = text.split(': ');
    return h(
      'li',
      {},
      h('span', { class: 'strong' }, title),
      rest.length > 0 && h('span', { class: 'small soft' }, rest.join(': ')),
    );
  };
  const fixed = news.filter((x) => x.startsWith(FIXED)).map((x) => x.slice(FIXED.length));
  const parts = [
    ['New', news.filter((x) => !x.startsWith(FIXED))],
    ['Fixed', fixed],
  ].filter(([, list]) => list.length);
  const more = parts.reduce((sum, [, list]) => sum + Math.max(0, list.length - MOST), 0);
  const box = h('div', { class: 'news' });
  const draw = () =>
    box.replaceChildren(
      ...parts.flatMap(([name, list]) => [
        h('h4', {}, name),
        h('ul', {}, (allNews ? list : list.slice(0, MOST)).map(line)),
      ]),
      ...(more
        ? [
            h(
              'button',
              { class: 'link quiet', type: 'button', onclick: flip },
              allNews ? 'Show less' : `Show ${more} more`,
            ),
          ]
        : []),
    );
  const flip = () => {
    allNews = !allNews;
    draw();
    box.querySelector('button').focus();
  };
  draw();
  return box;
}

const STEPS = [
  ['download', 'Downloading the new version'],
  ['copy', 'Saving a copy of your data'],
  ['start', 'Starting the new version'],
  ['check', 'Checking that it works'],
];
// While Porchlight is off, the new version starts.
const stepOf = (app) => (app.lost && app.state.update.step !== 'back' ? 'start' : app.state.update.step);
const isSlow = (app) => Date.now() / 1000 - app.state.update.since > 90;

// The steps change in place. Drawing the whole page again would make it blink.
let steps = null;
export function moveSteps(app) {
  if (!steps?.isConnected || !app.state.update.busy) return false;
  const next = busy(app);
  if (next.querySelectorAll('li').length !== steps.querySelectorAll('li').length) return false;
  const old = steps.querySelectorAll('li');
  next.querySelectorAll('li').forEach((li, n) => {
    if (li.className === old[n].className) return;
    old[n].className = li.className;
    if (li.hasAttribute('aria-current')) old[n].setAttribute('aria-current', 'step');
    else old[n].removeAttribute('aria-current');
    old[n].querySelector('i').replaceChildren(...li.querySelector('i').childNodes);
  });
  const words = next.querySelector('p').textContent;
  if (steps.querySelector('p').textContent !== words) steps.querySelector('p').textContent = words;
  return true;
}

function busy(app) {
  const next = app.state.update.busy;
  const step = stepOf(app);
  const at = STEPS.findIndex(([x]) => x === step);
  const words = {
    back: `It did not work. ${app.state.version} is coming back, and nothing is lost.`,
    start: 'Porchlight is off for a moment. This page goes on by itself.',
  };
  const slow = step === 'download' ? 'The download is slow. It goes on by itself.' : 'It takes longer than usual.';
  return h(
    'div',
    { class: 'update', role: 'status' },
    h('h3', {}, 'Updating to ' + next),
    step !== 'back' &&
      h(
        'ol',
        { class: 'progress' },
        STEPS.map(([, name], n) =>
          h(
            'li',
            { class: n < at ? 'done' : n === at ? 'now' : '', 'aria-current': n === at && 'step' },
            h('i', { 'aria-hidden': 'true' }, n < at && icon('check', 16)),
            name,
          ),
        ),
      ),
    h('p', { class: 'small soft' }, words[step] || (isSlow(app) ? slow : 'Usually less than a minute')),
  );
}

export function updatesPart(app, save, again) {
  const { update: u, version, settings } = app.state;
  if (u.busy) return (steps = busy(app));
  const wrong = h('p', { class: 'wrong-text', role: 'alert' });
  const patch = async (change, field, words) => {
    return (await save(change, field, words)) && again();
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
    {
      class: 'button',
      type: 'button',
      onclick: () =>
        patch({ skip: u.version }, null, { title: `${u.version} is skipped`, back: `${u.version} is offered again` }),
    },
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
        : [h('h3', {}, `Porchlight ${u.version} is ready`), h('p', { class: 'soft' }, `You have ${version}.`)],
      !on && byHand(),
      h(
        'div',
        { class: 'buttons' },
        on && press(failed ? 'Try again' : 'Update now', 'Starting', start, !failed),
        skip,
      ),
      wrong,
      // After the buttons, so a long list never pushes them away.
      !failed && u.news?.length > 0 && newsList(u.news),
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
  const show = h(
    'button',
    {
      class: 'button',
      type: 'button',
      onclick: () =>
        patch({ skip: '' }, null, { title: `${u.version} is offered again`, back: `${u.version} is skipped` }),
    },
    'Show it',
  );
  const look = press('Check now', 'Checking', () => ask('POST', 'update'), false);

  const checked = () => choice({ name: 'Last checked', help: moment(u.checked), field: look });

  const night = () => [
    choice({
      name: 'Update by itself',
      help: 'At night, when nothing is wrong',
      field: toggle('Update by itself', settings.autoUpdate, (autoUpdate, f) => patch({ autoUpdate }, f)),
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
  const fresh = !u.ready && u.last?.ok && u.last.version === version && Date.now() - u.last.at * 1000 < day;
  return [
    fresh &&
      h(
        'div',
        { class: 'update' },
        h('h3', {}, (u.last.auto ? 'Porchlight updated itself to ' : 'Updated to ') + version),
        u.last.news?.length > 0 && newsList(u.last.news),
      ),
    looking
      ? choice({ name: 'Porchlight ' + version, help: 'Looking for the newest version' })
      : u.ready
        ? [news(), checked()]
        : [
            choice({
              name: 'Porchlight ' + version,
              help: words(),
              field: !settings.noUpdates && u.can && (skipped ? show : look),
            }),
            skipped && !settings.noUpdates && checked(),
            wrong,
          ],
    u.can && !fresh && !u.ready && whatIsNew(version),
    !settings.noUpdates && u.can && on && night(),
    choice({
      name: 'Look for new versions',
      help: 'Once a day. It asks GitHub, and sends nothing about you.',
      field: toggle('Look for new versions', !settings.noUpdates, (x, f) => patch({ noUpdates: !x }, f)),
    }),
    details(),
  ];
}

// A row that opens something under it. It stays open when the page draws again.
const opened = new Set();
function opens(key, name, help, load) {
  const place = h('div');
  const button = h('button', { class: 'button', type: 'button', 'data-key': key });
  const show = async () => {
    const isOpen = opened.has(key);
    button.textContent = isOpen ? 'Close' : 'Show';
    button.setAttribute('aria-expanded', String(isOpen));
    if (!isOpen) return place.replaceChildren();
    try {
      const inside = await load();
      if (opened.has(key)) place.replaceChildren(inside);
    } catch (e) {
      place.replaceChildren(h('p', { class: 'wrong-text', role: 'alert' }, e.message));
    }
  };
  button.addEventListener('click', () => {
    if (!opened.delete(key)) opened.add(key);
    show();
  });
  show();
  return h('div', {}, choice({ name, help, field: button }), place);
}

const whatIsNew = (version) =>
  opens('news', 'What is new and fixed', 'In ' + version, async () => {
    const { news } = await ask('GET', 'news');
    return h('div', { class: 'update' }, newsList(news));
  });

// People see it before they copy it.
const details = () =>
  opens(
    'details',
    'Something wrong with Porchlight?',
    'See what happened, without names, addresses or passwords',
    async () => {
      const { text } = await ask('GET', 'details');
      return command(text, 'details');
    },
  );

// When somebody opens the page or comes back to it, Porchlight looks for the newest version.
// The first time the page waits for it, so the button does not move under your finger.
let asked = 0;
let looking = false;
export async function lookAgain(app, again) {
  const { update: u, settings } = app.state;
  if (u.busy || !u.can || settings.noUpdates || Date.now() - asked < 60_000) return;
  if (Date.now() / 1000 - u.checked < 60) return; // it did not get old yet
  asked = Date.now();
  if (again) {
    looking = true;
    again();
  }
  await ask('POST', 'update/look').catch(() => {});
  await app.refresh();
  if (!again) return;
  looking = false;
  again();
}

// When this changes, the page is drawn again, also while you only look at it.
export const updateMood = (app) => {
  const u = app.state.update;
  return JSON.stringify([u.busy, u.busy && [stepOf(app), isSlow(app)], u.helper, u.ready, u.version, u.last?.at]);
};
