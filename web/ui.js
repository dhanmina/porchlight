// Small helpers that every page uses.

export const h = (tag, props, ...children) => build(document.createElement(tag), props, children);
export const s = (tag, props, ...children) =>
  build(document.createElementNS('http://www.w3.org/2000/svg', tag), props, children);

function build(el, props, children) {
  for (const [key, value] of Object.entries(props || {})) {
    if (value === undefined || value === null || value === false) continue;
    if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
    else if (key === 'value' || key === 'checked' || key === 'disabled' || key === 'hidden') el[key] = value;
    else el.setAttribute(key, value === true ? '' : value);
  }
  el.append(...children.flat(3).filter((c) => c !== null && c !== undefined && c !== false && c !== ''));
  if (tagHasValue(el) && props && 'value' in props) el.value = props.value;
  return el;
}
const tagHasValue = (el) => el.tagName === 'SELECT';

const teeth = Array.from({ length: 8 }, (_, i) => {
  const x = Math.cos((i * Math.PI) / 4),
    y = Math.sin((i * Math.PI) / 4);
  return `M${(10 + 5.9 * x).toFixed(1)} ${(10 + 5.9 * y).toFixed(1)}L${(10 + 8.3 * x).toFixed(1)} ${(10 + 8.3 * y).toFixed(1)}`;
}).join('');
const SHAPES = {
  gear: `<circle cx="10" cy="10" r="5.7"/><circle cx="10" cy="10" r="2.1"/><path d="${teeth}" stroke-width="2.8" stroke-linecap="butt"/>`,
  plus: '<path d="M10 4v12M4 10h12"/>',
  check: '<path d="M4.500 10.500l3.500 3.500 7.500-8"/>',
  pin: '<path d="M7 3h6M8 3v5l-3 4h10l-3-4V3M10 12v5.500"/>',
  list: '<path d="M7.5 5H17M7.5 10H17M7.5 15H17M3.2 5h.1M3.2 10h.1M3.2 15h.1"/>',
  graph: '<path d="M3 3v14h14M6 12.500l3.200-4 3 2.500 4.300-5.500"/>',
  bell: '<path d="M5 13.500V9a5 5 0 0 1 10 0v4.500l1.500 1.500h-13zM8.300 17.300h3.400"/>',
  pause: '<path d="M7 4.500v11M13 4.500v11"/>',
  play: '<path d="M6.500 4.200v11.600L15.500 10z"/>',
  sort: '<path d="M6 4v12M3 13l3 3 3-3M14 16V4M11 7l3-3 3 3"/>',
  moon: '<path d="M16.500 11.800A7 7 0 0 1 8.200 3.500a7 7 0 1 0 8.300 8.300z"/>',
  plane: '<path d="M17.500 3L2.500 9l5 2.200L10 17l7.500-14zM7.500 11.200L17.500 3"/>',
  share:
    '<circle cx="7.500" cy="7" r="3"/><path d="M2 16.500a5.500 5.500 0 0 1 11 0M13 4.300a3 3 0 0 1 0 5.400M15 11.800a5.500 5.500 0 0 1 3 4.700"/>',
  look: '<circle cx="10" cy="10" r="7"/><path d="M10 3a7 7 0 0 1 0 14z" fill="currentColor"/>',
  clock: '<circle cx="10" cy="10" r="7"/><path d="M10 6v4.200l2.800 1.800"/>',
  lock: '<rect x="4" y="9" width="12" height="8" rx="1.500"/><path d="M6.500 9V6.500a3.500 3.500 0 0 1 7 0V9"/>',
  close: '<path d="M5 5l10 10M15 5L5 15"/>',
  back: '<path d="M12.500 3.500L6 10l6.500 6.500"/>',
  next: '<path d="M7.500 3.500L14 10l-6.500 6.500"/>',
  grip: '<path d="M4 7.500h12M4 12.500h12"/>',
  fresh:
    '<path d="M16 8.500A6.500 6.500 0 0 0 4.500 7M4 11.500A6.500 6.500 0 0 0 15.500 13M4.200 3.500V7h3.500M15.800 16.500V13h-3.500"/>',
  search: '<circle cx="9" cy="9" r="5"/><path d="M12.800 12.800L17 17"/>',
  boxes:
    '<rect x="3" y="3.500" width="14" height="5.500" rx="1.500"/><rect x="3" y="11" width="14" height="5.500" rx="1.500"/><path d="M6 6.250h.1M6 13.750h.1"/>',
  server: '<rect x="3" y="6.500" width="14" height="7" rx="1.500"/><path d="M6 10h.1M9 10h5"/>',
  web: '<circle cx="10" cy="10" r="7"/><path d="M3 10h14M10 3c5 4.500 5 9.500 0 14M10 3c-5 4.500-5 9.500 0 14"/>',
  apps: '<rect x="3.500" y="3.500" width="5" height="5" rx="1"/><rect x="11.500" y="3.500" width="5" height="5" rx="1"/><rect x="3.500" y="11.500" width="5" height="5" rx="1"/><rect x="11.500" y="11.500" width="5" height="5" rx="1"/>',
  device: '<rect x="3" y="4" width="14" height="9.500" rx="1.500"/><path d="M7 16.500h6"/>',
  port: '<path d="M7 3v4M13 3v4M5 7h10v3a5 5 0 0 1-10 0zM10 15v2.500"/>',
  names:
    '<path d="M4 4.500h12v9H9l-3.500 3v-3H4zM8.300 7.800a1.700 1.700 0 1 1 2.200 1.700c-.4.200-.5.400-.5.800M10 11.900h.1"/>',
};
export function icon(name, size = 22) {
  const el = s('svg', {
    class: 'icon',
    width: size,
    height: size,
    viewBox: '0 0 20 20',
    fill: 'none',
    stroke: 'currentColor',
    'stroke-width': 1.7,
    'stroke-linecap': 'round',
    'stroke-linejoin': 'round',
    'aria-hidden': 'true',
  });
  el.innerHTML = SHAPES[name];
  return el;
}
export const chevron = () => h('span', { class: 'chevron' }, icon('next', 18));

// The p. Its round part is the light: full when all is well, empty when something is down.
export function mark(height, mood = 'on') {
  const el = s('svg', {
    width: Math.round((height * 87) / 122),
    height,
    viewBox: '0 0 87 122',
    'aria-hidden': 'true',
    style: 'flex: none',
  });
  const light = {
    on: '<circle cx="51" cy="36" r="36" fill="var(--light)"/>',
    off: '<circle cx="51" cy="36" r="29.5" fill="none" stroke="var(--bad)" stroke-width="13"/>',
    wait: '<circle cx="51" cy="36" r="29.5" fill="none" stroke="var(--bar)" stroke-width="13"/>',
  }[mood];
  el.innerHTML = '<path d="M0 0h15v122H0z" fill="var(--ink)"/>' + light;
  return el;
}

// How it is right now, for the light in the p.
export const moodOf = (app) =>
  app.lost || !(app.state?.checked > 0)
    ? 'wait'
    : app.state.problems.some((p) => p.kind === 'down' || p.kind === 'blind')
      ? 'off'
      : 'on';
const MOODS = { on: 'Everything is up', off: 'Something is down', wait: 'Porchlight does not know yet' };
export const moodWords = (mood) => MOODS[mood];

export class Refused extends Error {
  status = 0;
}
export async function ask(method, path, body) {
  let res;
  try {
    res = await fetch('/api/' + path, {
      method,
      body: body === undefined ? undefined : JSON.stringify(body),
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
    });
  } catch {
    throw new Refused('Porchlight does not answer. Is it still running?');
  }
  const data = await res.json().catch(() => ({}));
  if (res.status === 401 && !['login', 'hello'].includes(path)) {
    dispatchEvent(new Event('signed-out'));
  }
  if (!res.ok) throw Object.assign(new Refused(data.error || 'That did not work.'), { status: res.status });
  return data;
}

// Words. Porchlight talks like a person, never "99.97%".
let look = { clock: 'auto', heat: 'c', style: 'soft', color: 'c1' };
// The name of what has the focus, so it can get it back after drawing.
export const focusKey = () => (document.activeElement instanceof HTMLElement ? document.activeElement.dataset.key : '');
export const lookNow = () => look;
export const setLook = (next) => {
  look = next;
};
/** @returns {Intl.DateTimeFormatOptions} */
const hours = () => (look.clock === '12' ? { hour12: true } : look.clock === '24' ? { hourCycle: 'h23' } : {});
export const clock = (t) =>
  new Date(t * 1000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit', ...hours() });
export const day = (t) => new Date(t * 1000).toLocaleDateString([], { month: 'short', day: 'numeric' });
export const moment = (t) => day(t) + ', ' + clock(t);
export const hourName = (n) =>
  new Date(2026, 0, 1, n).toLocaleTimeString([], {
    hour: 'numeric',
    ...(look.clock === '24' ? { minute: '2-digit' } : {}),
    ...hours(),
  });
const many = (n, word) => n + ' ' + word + (n === 1 ? '' : 's');
export function span(seconds) {
  const minutes = Math.round(seconds / 60);
  if (seconds < 60) return many(Math.max(1, Math.floor(seconds)), 'second');
  if (minutes < 60) return many(minutes, 'minute');
  if (minutes < 2880)
    return (
      many(Math.floor(minutes / 60), 'hour') + (minutes % 60 && minutes < 600 ? ' ' + many(minutes % 60, 'minute') : '')
    );
  return many(Math.floor(minutes / 1440), 'day');
}
export const percent = (v) => (v === null || v === undefined ? '–' : Math.round(v) + '%');
export const ms = (v) =>
  v === null || v === undefined
    ? '–'
    : v >= 1000
      ? (v / 1000).toFixed(1) + ' s'
      : v < 1
        ? 'under 1 ms'
        : Math.round(v) + ' ms';
export const toHeat = (c) => (look.heat === 'f' ? (c * 9) / 5 + 32 : c);
export const fromHeat = (v) => (look.heat === 'f' ? ((v - 32) * 5) / 9 : v);
export const heatUnit = () => (look.heat === 'f' ? '°F' : '°C');
export const heat = (c) => (c === null || c === undefined ? '–' : Math.round(toHeat(c)) + ' ' + heatUnit());
export const say = (what, v) => (what === 'time' ? ms(v) : what === 'heat' ? heat(v) : percent(v));
export function bytes(n) {
  if (n >= 1024 ** 4) return (n / 1024 ** 4).toFixed(1) + ' TB';
  if (n >= 1024 ** 3) return (n / 1024 ** 3).toFixed(n < 10 * 1024 ** 3 ? 1 : 0) + ' GB';
  return Math.max(1, Math.round(n / 1024 ** 2)) + ' MB';
}
export const usedOf = (used, total) => bytes(used) + ' of ' + bytes(total) + ' used';
export const WHAT = { memory: 'memory', cpu: 'CPU', disk: 'disk', heat: 'temperature', time: 'answer time' };
export const big = (text) => text[0].toUpperCase() + text.slice(1);

// Point at a name, or hold it on a phone, and the other lines fade.
export function lighter(light) {
  let held = false;
  let on = null;
  const props = (id) => {
    let timer;
    const set = (next) => {
      clearTimeout(timer);
      on = next;
      light(next);
    };
    return {
      onpointerenter: (e) => e.pointerType === 'mouse' && set(id),
      onpointerleave: () => set(null),
      onpointerdown: (e) => {
        held = false;
        if (e.pointerType === 'mouse') return;
        timer = setTimeout(() => {
          held = true;
          set(id);
        }, 350);
      },
      onpointerup: () => set(held || on === null ? null : on),
      onpointercancel: () => set(null),
      oncontextmenu: (e) => e.preventDefault(),
      onfocus: (e) => e.target.matches(':focus-visible') && set(id),
      onblur: () => set(null),
    };
  };
  return { props, isHeld: () => held };
}

export const STATUS = {
  working: ['Working', 'good fine'],
  down: ['Down', 'bad'],
  trying: ['Checking again', 'warn'],
  off: ['Off on purpose', 'soft'],
  paused: ['Paused', 'soft'],
  unknown: ['Cannot tell', 'warn'],
  new: ['First check', 'soft'],
  away: ['Not here yet', 'soft'],
};

// A container is not just down: it stopped, restarts again and again, or is not healthy.
const HOW = { stopped: 'Stopped', loops: 'Restarts', sick: 'Not healthy' };
// "1 is" or "3 are"
export const counted = (n, one, more) => `${n} ${n === 1 ? one : more}`;

export const statusOf = (t) =>
  t.status === 'down' && HOW[t.how]
    ? [HOW[t.how], 'bad']
    : t.kind === 'container' && t.status === 'working'
      ? ['Running', 'good fine']
      : STATUS[t.status];

// A question before something big. Only what cannot be undone is red.
export function sure(title, text, yes, look = 'danger') {
  return new Promise((answer) => {
    const box = h(
      'dialog',
      {
        'aria-label': title,
        onclose: () => {
          box.remove();
          answer(box.returnValue === 'yes');
        },
      },
      h('h2', {}, title),
      h('p', {}, text),
      h(
        'form',
        { method: 'dialog', class: 'buttons' },
        h('button', { class: 'button', value: 'no' }, 'Cancel'),
        h('button', { class: 'button ' + look, value: 'yes' }, yes),
      ),
    );
    document.body.append(box);
    box.showModal();
  });
}

// A command with a Copy button. The page may be plain http, where the clipboard is not allowed.
const copyButton = (text) => {
  const button = h('button', { class: 'button', type: 'button' }, 'Copy');
  button.addEventListener('click', async () => {
    const pre = button.closest('.command').querySelector('pre');
    try {
      await navigator.clipboard.writeText(text());
    } catch {
      getSelection().selectAllChildren(pre);
      document.execCommand('copy');
    }
    button.textContent = 'Copied';
    setTimeout(() => {
      button.textContent = 'Copy';
    }, 1500);
  });
  return button;
};

// A command to run somewhere, with its Copy button beside it.
export function command(text, look = '') {
  return h(
    'div',
    { class: 'command short ' + look },
    h('pre', {}, text),
    copyButton(() => text),
  );
}

// Not every server has curl, and not every router has it either. The choice stays on this device.
const GET = { curl: 'curl -fsS', wget: 'wget -qO-' };
export const kept = (key, options, normal) => {
  try {
    const v = localStorage.getItem(key);
    return options.includes(v) ? v : normal;
  } catch {
    return normal;
  }
};
export const keepHere = (key, v) => {
  try {
    localStorage.setItem(key, v);
  } catch {}
};

// How to read a graph, until you did it once on this device.
export const knowsGraphs = () => keepHere('graphs', 'known');
export const graphHint = (which) =>
  kept('graphs', ['known'], '')
    ? ''
    : (matchMedia('(hover: hover)').matches ? 'Move over ' : 'Touch ') + which + ' to see each moment.';

// The same command with curl or wget. make gets the start of it, like "curl -fsS".
export function getCommand(make, first = 'curl') {
  let tool = kept('tool', Object.keys(GET), first);
  const pre = h('pre');
  const tabs = Object.keys(GET).map((name) =>
    h(
      'button',
      {
        type: 'button',
        'data-tool': name,
        onclick: () => {
          keepHere('tool', name);
          dispatchEvent(new CustomEvent('tool', { detail: name }));
        },
      },
      name,
    ),
  );
  const show = () => {
    pre.textContent = make(GET[tool]);
    for (const b of tabs) b.setAttribute('aria-pressed', String(b.dataset.tool === tool));
  };
  const box = h(
    'div',
    { class: 'command' },
    h(
      'div',
      { class: 'command-top' },
      h('div', { class: 'ranges', role: 'group', 'aria-label': 'What your server has' }, tabs),
      copyButton(() => pre.textContent),
    ),
    pre,
  );
  // Two commands on one page change together.
  const change = (e) => {
    if (!box.isConnected) removeEventListener('tool', change);
    tool = e.detail;
    show();
  };
  addEventListener('tool', change);
  show();
  return box;
}
export const scriptCommand = (key, what = 'install') =>
  getCommand((get) => `${get} ${location.origin}/script/${key} | sh -s ${what}`);

// A pause without an end is a time very far away.
const FOREVER = 2 ** 40;
export const isForever = (t) => t >= FOREVER;
export const pausedWords = (t) =>
  isForever(t) ? 'until you turn it on' : 'until ' + (t - Date.now() / 1000 > 72000 ? moment(t) : clock(t));

// "Pause" with its little list. thing is an ID, or '' for everything.
export function pauseButton(thing, until, changed) {
  const now = Date.now() / 1000;
  const set = async (t) => {
    await ask('POST', 'pause', { thing, until: Math.round(t) });
    changed();
  };
  if (until > now) {
    return h('button', { class: 'button with-icon', onclick: () => set(0) }, icon('play', 20), 'Turn it on');
  }
  const morning = new Date();
  if (morning.getHours() >= 8) morning.setDate(morning.getDate() + 1);
  morning.setHours(8, 0, 0, 0);
  return menuButton(
    [icon('pause', 20), 'Pause'],
    [
      ['1 hour', () => set(now + 3600)],
      ['4 hours', () => set(now + 4 * 3600)],
      ['Until ' + hourName(8), () => set(morning.getTime() / 1000)],
      ['Until I turn it on', () => set(-1)],
    ],
    'with-icon',
  );
}

// A button that opens a small list. Each line has its words and what it does.
export function menuButton(words, lines, look = '') {
  const popup = h('div', { class: 'popup', hidden: true });
  const show = (yes) => {
    popup.hidden = !yes;
    button.setAttribute('aria-expanded', yes);
    popup.classList.remove('other-side');
    const { left, right } = popup.getBoundingClientRect();
    if (yes && (left < 8 || right > innerWidth - 8)) popup.classList.add('other-side');
  };
  for (const [text, work] of lines) {
    const pick = (e) => {
      show(false);
      return work(e);
    };
    popup.append(h('button', { type: 'button', onclick: pick }, text));
  }
  const open = () => show(popup.hidden);
  const button = h('button', { class: 'button ' + look, 'aria-expanded': 'false', onclick: open }, words);
  const holder = h(
    'span',
    {
      class: 'holder',
      onkeydown: (e) => {
        if (e.key === 'Escape') {
          show(false);
          button.focus();
        }
      },
      onfocusout: (e) => {
        if (e.relatedTarget && !holder.contains(e.relatedTarget)) show(false);
      },
    },
    button,
    popup,
  );
  const outside = (e) => {
    if (!holder.isConnected) removeEventListener('pointerdown', outside);
    else if (!holder.contains(e.target)) show(false);
  };
  addEventListener('pointerdown', outside);
  return holder;
}

// One container, VM or host from Proxmox, ready to add. What is off now may stay off.
export const fromProxmox = (g) => ({
  name: g.name || g.ref,
  kind: 'proxmox',
  address: g.ref,
  okayOff: !g.up,
  runsOn: g.type === 'node' ? '' : 'node/' + g.node,
});

export const isPhone = () => matchMedia('(max-width: 760px)').matches;

// A box for a password. With "Show" you see what you typed, or what the browser filled in.
export function passwordBox(props = {}) {
  const input = h('input', { class: 'field', type: 'password', name: 'password', required: true, ...props });
  const show = (on) => {
    input.type = on ? 'text' : 'password';
    button.textContent = on ? 'Hide' : 'Show';
    button.setAttribute('aria-label', on ? 'Hide the password' : 'Show the password');
  };
  const button = h('button', { class: 'show', type: 'button', onclick: () => show(input.type === 'password') });
  show(false);
  // Hidden again when it goes out, and then the browser also offers to save it.
  setTimeout(() => input.form?.addEventListener('submit', () => show(false), { capture: true }));
  return { input, box: h('span', { class: 'secret' }, input, button) };
}
