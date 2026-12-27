// Starts the page, keeps it fresh, and shows the right part for each address.
import { h, icon, mark, moodOf, moodWords, ask, setLook } from './ui.js';
import { loginPage } from './login.js';
import { overviewPage } from './overview.js';
import { thingPage } from './thing.js';
import { graphsPage } from './graphs.js';
import { addPage } from './add.js';
import { settingsPage } from './settings.js';

const root = document.getElementById('app');
export const app = { state: null, refresh, go };
let page = null;
let timer = null;
let newest = 0;

const TABS = [
  ['Overview', '/', 'list'],
  ['Graphs', '/graphs', 'graph'],
  ['Add', '/add', 'plus'],
  ['Settings', '/settings', 'gear'],
];

// Where you were on the overview, so going back does not start at the top again.
let wasAt = 0;

export function go(path, replace) {
  const from = location.pathname;
  if (from === '/') wasAt = scrollY;
  if (path !== location.pathname) history[replace ? 'replaceState' : 'pushState']({}, '', path);
  show();
  scrollTo(0, path === '/' && from.startsWith('/thing/') ? wasAt : 0);
}

addEventListener('popstate', show);
addEventListener('signed-out', () => {
  if (app.state) start();
});
document.addEventListener('click', (e) => {
  const link = e.target.closest('a[href^="/"]');
  if (!link || link.hasAttribute('download') || e.metaKey || e.ctrlKey || e.shiftKey || e.button) return;
  e.preventDefault();
  go(link.getAttribute('href'));
});
document.addEventListener('visibilitychange', () => {
  if (!document.hidden && app.state) refresh();
});

function show() {
  const path = location.pathname;
  const [, first, id, more] = path.split('/');
  // Moving inside one page keeps what is typed and where you scrolled.
  if (page?.moved?.(path)) return mark2(path);
  page?.leave?.();
  page =
    first === 'thing'
      ? thingPage(app, id, more)
      : first === 'graphs'
        ? graphsPage(app, id)
        : first === 'add'
          ? addPage(app, id)
          : first === 'settings'
            ? settingsPage(app, id)
            : overviewPage(app);
  const here = (link) => (link === '/' ? !first || first === 'thing' : path.startsWith(link)) && 'page';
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
          { class: 'tabs' },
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
                class: 'square',
                href: '/settings',
                'aria-label': 'Settings',
                title: 'Settings',
                'aria-current': here('/settings'),
              },
              icon('gear'),
            ),
          ),
        ),
      ),
      h('main', {}, page.el),
    ),
    h(
      'nav',
      { class: 'bottom' },
      TABS.map(([name, link, shape]) => h('a', { href: link, 'aria-current': here(link) }, icon(shape, 24), name)),
    ),
  );
  document.title = page.title ? page.title + ' · Porchlight' : 'Porchlight';
  shine();
}

// The p in the top bar and the icon of the tab show the status on every page.
function shine() {
  const mood = moodOf(app);
  const logo = root.querySelector('.logo');
  if (logo && logo.dataset.mood !== mood) {
    logo.dataset.mood = mood;
    logo.querySelector('svg').replaceWith(mark(26, mood));
    logo.setAttribute('aria-label', 'Porchlight. ' + moodWords(mood));
    logo.title = moodWords(mood);
  }
  // A small dot on the gear: there is a new version.
  document.documentElement.dataset.update = app.state?.update?.ready ? 'ready' : '';
  const icon = document.querySelector('link[rel=icon]');
  const file = mood === 'on' ? '/icon.svg' : `/icon-${mood}.svg`;
  if (icon.getAttribute('href') !== file) icon.setAttribute('href', file);
}
const mark2 = () => {
  document.title = page.title ? page.title + ' · Porchlight' : 'Porchlight';
};

// After an update the page loads itself again, but never while you are typing.
const myVersion = document.querySelector('meta[name=version]').content;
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
    if (isOld(next.version)) return;
    app.state = next;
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
  timer = setTimeout(refresh, document.hidden ? 60000 : 5000);
}

async function start() {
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
    timer = setTimeout(start, 4000);
    return;
  }
  showTheme(hello.theme);
  if (hello.signedIn) {
    await refresh();
    if (app.state) show();
    return;
  }
  root.replaceChildren(loginPage(hello, start));
}
start();
