// Moving between the pages. There is one rule: back is where you came from, just as you left it.
// Every step in the browser's history knows its number, where it came from, which tab it
// belongs to, and how its page looked. So our back links and the browser's own do the same.
import { h, icon } from './ui.js';

history.scrollRestoration = 'manual';

const here = () => location.pathname + location.search;
const now = () => history.state || {};
const tabFor = (path) => ['/graphs', '/add', '/settings'].find((x) => path.startsWith(x)) || '/';

let app = null;
let show = null;

const page = () => app.page?.() ?? null;
const nameOf = (p) => p?.name || p?.title || 'Overview';

// What the page looks like now, for when you come back.
function remember() {
  if (!page() || !app.state) return;
  history.replaceState({ ...now(), y: scrollY, view: page().view?.() ?? null }, '');
}

// The page may still be loading, so it says when it is as high as before.
async function returnTo(y) {
  const mine = page();
  await mine?.ready;
  if (page() === mine) scrollTo(0, y || 0);
}

// How the page looked the last time, or nothing when you open it fresh.
export const lastView = () => now().view || {};

// main: one of the tabs, a new beginning. instead: the page you leave is finished, like a form
// that was saved, or it is only another part of the same page.
export function go(path, { main = false, instead = false } = {}) {
  const old = now();
  const next = path.split('?')[0];
  if (path === here()) {
    if (old.inside && document.querySelector('.inside:not([hidden])')) return history.back();
    scrollTo(0, 0);
    if (!main) return;
  }
  remember();
  const tab = next.startsWith('/thing/') && !main ? (old.tab === '/graphs' ? '/graphs' : '/') : tabFor(next);
  if (instead || path === here()) {
    history.replaceState({ n: old.n || 0, from: main ? null : old.from, tab }, '', path);
  } else {
    const from = main ? null : { path: here(), name: nameOf(page()) };
    history.pushState({ n: (old.n || 0) + 1, from, tab }, '', path);
  }
  show();
  scrollTo(0, 0);
}

// back goes to the page you came from. Without one, it goes to the page that is one level up.
export function back(normal = '/') {
  if (now().from && now().n > 0) history.back();
  else go(normal, { main: !normal.startsWith('/thing/'), instead: true });
}

// finished leaves a form that is done, so going back never opens it again.
export function finished(path) {
  const old = now();
  if (old.from?.path.startsWith('/add')) history.replaceState({ ...old, from: null }, '');
  go(path, { instead: true });
}

// The link at the top of a page. normal is used when you did not come from another page.
export function backLink(normal, name, props = {}) {
  const from = now().from;
  return h(
    'a',
    { class: 'back', href: from?.path || normal, 'data-back': normal, ...props },
    icon('back', 20),
    from?.name || name,
  );
}
export const cameFrom = () => now().from;
export const tabNow = () => now().tab || tabFor(location.pathname);

export function startMoving(theApp, draw) {
  app = theApp;
  show = draw;
  app.go = go;
  app.back = back;
  app.finished = finished;
  addEventListener('popstate', () => {
    const { y } = now();
    show();
    returnTo(y);
  });
  addEventListener('pagehide', remember);
  document.addEventListener('click', (e) => {
    /** @type {HTMLAnchorElement} */
    const link = /** @type {Element} */ (e.target).closest('a[href^="/"]');
    if (!link || link.hasAttribute('download') || e.metaKey || e.ctrlKey || e.shiftKey || e.button) return;
    e.preventDefault();
    if (link.dataset.back) return back(link.dataset.back);
    go(link.getAttribute('href'), {
      main: Boolean(link.closest('.top, .bottom')),
      instead: link.hasAttribute('data-instead'),
    });
  });
}

// After a reload, the page opens at the same place.
export const reopen = () => returnTo(now().y);
