// Starts the page, keeps it fresh, and shows the right part for each address.
import { h, icon, mark, moodOf, moodWords, ask, setLook, Refused, page as closing } from './ui.js';
import { loginPage } from './login.js';
import { overviewPage } from './overview.js';
import { thingPage } from './thing.js';
import { graphsPage } from './graphs.js';
import { addPage } from './add.js';
import { containersPage } from './containers.js';
import { settingsPage } from './settings.js';
import { movePage } from './move.js';
import { welcome } from './welcome.js';
import { answers, notSaved, tell } from './toast.js';
import { go, reopen, startMoving, tabNow } from './nav.js';

const root = document.getElementById('app');
export const app = { state: null, refresh, redraw, page: () => page };
let page = null;
let timer = null;
let newest = 0;

const TABS = [
  ['Overview', '/', 'list'],
  ['Graphs', '/graphs', 'graph'],
  ['Add', '/add', 'plus'],
  ['Settings', '/settings', 'gear'],
];

const NOTICES = { ready: 'Update ready', updated: 'Updated', failed: 'Update failed' };

addEventListener('pagehide', () => (closing.closes = true), true);
addEventListener('pageshow', () => (closing.closes = false));
addEventListener('signed-out', () => {
  if (app.state) start('', 'You were signed out here. Sign in again.');
});
// A press that did not work must say so, also where nobody thought of it.
addEventListener('unhandledrejection', (e) => {
  if (!(e.reason instanceof Refused)) return;
  e.preventDefault();
  if (e.reason.status !== 401) notSaved(e.reason.message, 'That did not work');
  if (e.reason.status === 404) refresh();
});
document.addEventListener('visibilitychange', () => {
  if (document.hidden || !app.state) return;
  refresh();
  page?.back?.();
});

function show() {
  const path = location.pathname;
  const [, first, id, more] = path.split('/');
  // A server that you opened from Graphs still belongs to Graphs.
  const tab = tabNow();
  // Moving inside one page keeps what is typed and where you scrolled.
  if (page?.moved?.(path)) return mark2();
  page?.leave?.();
  page =
    first === 'thing'
      ? thingPage(app, id, more)
      : first === 'graphs'
        ? graphsPage(app, id)
        : first === 'add'
          ? addPage(app, id)
          : first === 'containers'
            ? containersPage(app, false)
            : first === 'settings'
              ? settingsPage(app, id)
              : first === 'move'
                ? movePage(app)
                : overviewPage(app);
  const here = (link) => link === tab && 'page';
  root.replaceChildren(
    h(
      'div',
      { class: 'frame' + (first === 'settings' ? ' still' : '') },
      h(
        'header',
        { class: 'top' },
        h('a', { class: 'logo', href: '/' }, mark(26), 'orchlight'),
        h(
          'nav',
          { class: 'tabs', 'aria-label': 'Pages' },
          TABS.slice(0, 2).map(([name, link]) =>
            h('a', { class: 'tab', href: link, 'aria-current': here(link) }, name),
          ),
          h(
            'span',
            { class: 'buttons' },
            h('a', { class: 'button with-icon', href: '/add', 'aria-current': here('/add') }, icon('plus', 20), 'Add'),
            h(
              'a',
              {
                class: 'square gear',
                href: '/settings',
                'aria-label': 'Settings',
                title: 'Settings',
                'aria-current': here('/settings'),
              },
              icon('gear'),
              h('span'),
            ),
          ),
        ),
      ),
      h('main', {}, page.el),
    ),
    h(
      'nav',
      { class: 'bottom', 'aria-label': 'Pages' },
      TABS.map(([name, link, shape]) =>
        h(
          'a',
          { class: link === '/settings' && 'gear', href: link, 'aria-current': here(link) },
          icon(shape, 24),
          h('span', {}, name),
        ),
      ),
    ),
  );
  document.title = page.title ? page.title + ' · Porchlight' : 'Porchlight';
  shine();
}

// Undo can change what is on the page. Whoever types goes on typing.
function redraw() {
  if (!app.state || document.activeElement?.matches('input:not([type=checkbox]), textarea')) return;
  // What is open inside a page changes itself, or it would close.
  if (document.querySelector('.inside:not([hidden])')) return dispatchEvent(new Event('undone'));
  const y = scrollY;
  const inner = document.querySelector('.sides > .card')?.scrollTop ?? 0;
  show();
  scrollTo(0, y);
  document.querySelector('.sides > .card')?.scrollTo(0, inner);
}

// The p in the top bar and the icon of the tab show the status on every page.
function shine() {
  const mood = moodOf(app);
  /** @type {HTMLElement} */
  const logo = root.querySelector('.logo');
  if (logo && logo.dataset.mood !== mood) {
    logo.dataset.mood = mood;
    logo.querySelector('svg').replaceWith(mark(26, mood));
    logo.setAttribute('aria-label', 'Porchlight. ' + moodWords(mood));
    logo.title = moodWords(mood);
  }
  // News about Porchlight itself is at the gear, never in the line about your servers.
  const notice = app.state?.update?.notice || '';
  document.documentElement.dataset.update = notice;
  // When something is down, only the dot stays.
  const words = mood === 'on' ? (NOTICES[notice] ?? '') : '';
  for (const gear of root.querySelectorAll('.gear')) {
    const text = gear.querySelector('span');
    const small = gear.classList.contains('square');
    if (text.dataset.words === words) continue;
    text.dataset.words = words;
    text.textContent = words || (small ? '' : 'Settings');
    gear.classList.toggle('wide', small && Boolean(words));
    gear.setAttribute('href', words ? '/settings/updates' : '/settings');
    gear.setAttribute('aria-label', words ? 'Settings. ' + words : 'Settings');
    if (small) gear.setAttribute('title', words ? '' : 'Settings');
  }
  const icon = document.querySelector('link[rel=icon]');
  const file = mood === 'on' ? '/icon.svg' : `/icon-${mood}.svg`;
  if (icon.getAttribute('href') !== file) icon.setAttribute('href', file);
}
const mark2 = () => {
  document.title = page.title ? page.title + ' · Porchlight' : 'Porchlight';
};

// After an update the page loads itself again, but never while you are typing.
const myVersion = document.querySelector('meta[name=version]').getAttribute('content');
function isOld(version) {
  if (
    version === myVersion ||
    document.activeElement?.matches('input, textarea, select') ||
    document.querySelector('dialog')
  ) {
    return false;
  }
  try {
    if (sessionStorage.getItem('loaded') === version) return false; // once is enough
    sessionStorage.setItem('loaded', version);
    sessionStorage.setItem('before', root.innerHTML); // so the page is never empty in between
  } catch {
    return false;
  }
  location.reload();
  return true;
}

async function refresh() {
  clearTimeout(timer);
  const mine = ++newest;
  try {
    const next = await ask('GET', 'state');
    if (mine !== newest) return;
    next.got = Date.now();
    if (!next.update.busy && isOld(next.version)) return;
    const { busy, last } = next.update;
    // The Updates page says it already.
    if (app.state?.update.busy && !busy && last?.ok && location.pathname !== '/settings/updates') {
      tell({
        title: 'Porchlight is updated to ' + last.version,
        action: ["What's new", () => go('/settings/updates')],
      });
    }
    app.state = next;
    if (app.lost) answers();
    app.lost = '';
    setLook(next.settings.look);
    showTheme(next.settings.look.theme);
  } catch (e) {
    if (mine !== newest) return;
    app.lost = e.message;
  }
  if (app.state) {
    page?.fresh?.();
    shine();
  }
  clearTimeout(timer);
  // During an update or the first look, every second counts.
  const soon = app.state?.update?.busy || app.state?.settings.docker.first ? 1000 : 5000;
  timer = setTimeout(refresh, document.hidden ? 60000 : soon);
}

// arrived is set right after somebody typed the password: 'back', or 'new' the first time.
async function start(arrived = '', why = '') {
  clearTimeout(timer);
  app.state = null;
  page?.leave?.();
  page = null;
  let hello;
  try {
    hello = await ask('GET', 'hello');
  } catch {
    root.replaceChildren(
      h(
        'div',
        { class: 'login' },
        mark(68, 'off'),
        h('h1', {}, 'Porchlight does not answer'),
        h('p', { class: 'soft' }, 'It may be restarting. This page tries again by itself.'),
      ),
    );
    timer = setTimeout(() => start(arrived), 4000);
    return;
  }
  showTheme(hello.theme);
  if (hello.signedIn) {
    await refresh();
    if (!app.state) {
      timer = setTimeout(() => start(arrived), 4000);
      return;
    }
    if (arrived) await welcome(app, root, arrived === 'new');
    show();
    reopen();
    if (arrived) root.firstElementChild.classList.add('arrives');
    return;
  }
  root.replaceChildren(loginPage(hello, () => start(hello.new ? 'new' : 'back'), why));
}
startMoving(app, show);
start();
