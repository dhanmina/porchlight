// Keeps the page to share fresh. It is the only script that strangers get, and always this same
// text, so the browser runs nothing else. Names go in as text, never as HTML.
(() => {
  const EVERY = 10_000;
  const LATER = 60_000;
  const LONG = 600_000;
  const $ = (name) => document.querySelector(name);
  const make = (tag, text, look) => {
    const el = document.createElement(tag);
    el.textContent = text;
    if (look) el.className = look;
    return el;
  };
  const write = (el, text) => {
    if (el.textContent !== text) el.textContent = text;
  };
  const light = (mood) => {
    const circle = $('circle');
    const full = mood === 'good';
    circle.setAttribute('r', full ? '36' : '29.5');
    circle.setAttribute('fill', full ? 'var(--light)' : 'none');
    circle.setAttribute('stroke', full ? 'none' : mood === 'bad' ? 'var(--bad)' : 'var(--wait)');
    circle.setAttribute('stroke-width', '13');
  };
  const owner = (text) => {
    if (!text) return $('.owner')?.remove();
    if (!$('.owner')) document.body.prepend(make('p', '', 'owner'));
    write($('.owner'), text);
  };
  let last = '';
  let good = Date.now();
  let fails = 0;
  let timer = 0;
  let turn = 0;
  // Without a footer there is no page now. This script is on that page too, and waits for it.
  let away = $('footer') ? 0 : Date.now();

  const show = ({ page, own }) => {
    document.body.className = '';
    good = Date.now();
    write($('.ago'), page.Ago);
    owner(own);
    const now = JSON.stringify({ ...page, Ago: '' });
    if (now === last) return;
    last = now;
    document.title = page.Title;
    write($('header p'), page.Title);
    write($('h1'), page.Big);
    light(page.Mood);
    const list = document.createElement('ul');
    for (const row of page.Rows ?? []) {
      const line = document.createElement('li');
      line.append(make('b', row.Name), make('span', row.Word, row.Tone), make('small', row.Lately));
      list.append(line);
    }
    $('main').replaceChildren(...(page.Note ? [make('p', page.Note, 'note')] : []), ...(list.firstChild ? [list] : []));
  };

  // The owner took it away, so nothing of it stays.
  const gone = ({ title, text }) => {
    document.title = title;
    document.body.className = '';
    owner('');
    write($('header p'), 'Porchlight');
    write($('h1'), title);
    light('wait');
    $('main').replaceChildren(make('p', text, 'note'));
    $('footer')?.remove();
    away ||= Date.now();
  };

  const lost = () => {
    fails++;
    if (fails < 2) return;
    last = '';
    document.body.className = 'lost';
    const at = new Date(good).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
    write($('h1'), `Not reachable. This is how it was at ${at}.`);
    write($('.ago'), '');
    light('wait');
  };

  const look = async () => {
    clearTimeout(timer);
    if (document.hidden) return;
    const mine = ++turn;
    try {
      const answer = await fetch(location.pathname + '/now', { cache: 'no-store', signal: AbortSignal.timeout(8000) });
      const data = await answer.json();
      if (mine !== turn) return;
      if (data.gone) gone(data.gone);
      else if (!data.page) throw new Error();
      else if (away) return location.reload();
      else show(data);
      fails = 0;
    } catch {
      if (mine !== turn) return;
      if (!away) lost();
    }
    const slow = away ? Date.now() - away > LONG : fails >= 5;
    timer = setTimeout(look, slow ? LATER : EVERY);
  };
  document.addEventListener('visibilitychange', look);
  addEventListener('pageshow', (e) => e.persisted && look());
  timer = setTimeout(look, EVERY);
})();
