"""Opens every page of Porchlight on a Mac and an iPhone, dark and light, and looks for mistakes:
errors, sideways scrolling, words that are cut, buttons that are too small, and the rules of
axe-core for people who cannot see or press well.

  python3 pages.py ./porchlight pictures/ [path to axe.min.js]
"""
import json, os, re, sys
from playwright.sync_api import sync_playwright
from home import Home, PASSWORD

LOOK = """() => {
  const out = [], seen = new Set(), wide = innerWidth;
  const say = (what, el) => {
    const text = (el.getAttribute('aria-label') || el.textContent || el.tagName).trim().replace(/\\s+/g, ' ').slice(0, 50);
    const line = what + ': ' + el.tagName.toLowerCase() + (el.className && typeof el.className === 'string' ? '.' + el.className.split(' ').join('.') : '') + ' "' + text + '"';
    if (!seen.has(line)) seen.add(line), out.push(line);
  };
  if (document.documentElement.scrollWidth > wide) out.push('sideways: ' + document.documentElement.scrollWidth + ' of ' + wide);
  for (const el of document.querySelectorAll('body *')) {
    const box = el.getBoundingClientRect(), css = getComputedStyle(el);
    if (!box.width || !box.height || css.visibility === 'hidden' || el.closest('svg') && el.tagName !== 'svg') continue;
    if (el.matches('a, button, select, input, summary') && !el.matches('.link, p a, small a, span a, .soft a')) {
      if (box.height < (matchMedia('(pointer: coarse)').matches ? 40 : 28) && !el.matches('input[type=checkbox], input[type=radio], input[hidden]')) say('small ' + Math.round(box.width) + 'x' + Math.round(box.height), el);
    }
    if (box.right > wide + 1 && css.position !== 'fixed' && !el.closest('[style*=overflow], .chips, .scroll')) say('outside', el);
    if (!el.children.length && el.textContent.trim()) {
      if (el.scrollWidth > el.clientWidth + 1 && css.overflow !== 'visible' && css.textOverflow !== 'ellipsis') say('cut', el);
      if (/undefined|NaN|\\[object|null|Invalid Date/.test(el.textContent)) say('strange words', el);
    }
  }
  return out;
}"""

SIZES = {'mac': (1452, 770, 1.25, False), 'phone': (402, 800, 2, True)}


def pages(home):
    i = home.ids
    yield 'overview', '/'
    yield 'server', '/thing/' + i['nas']
    yield 'container', '/thing/' + i['media']
    yield 'website', '/thing/' + i['Jellyfin']
    yield 'internet', '/thing/internet'
    yield 'server-settings', f"/thing/{i['nas']}/settings"
    yield 'website-settings', f"/thing/{i['Jellyfin']}/settings"
    yield 'graphs', '/graphs'
    yield 'compare', '/graphs/new'
    yield 'add', '/add'
    for kind in ('website', 'server', 'proxmox', 'find', 'port', 'device', 'dns', 'docker'):
        yield 'add-' + kind, '/add/' + kind
    yield 'settings', '/settings'
    for part in ('alerts', 'quiet', 'overview', 'messages', 'share', 'proxmox', 'look', 'checks', 'safety', 'updates'):
        yield 'settings-' + part, '/settings/' + part


def sign_in(browser, home, size, theme, axe=None):
    w, h, scale, touch = SIZES[size]
    context = browser.new_context(viewport={'width': w, 'height': h}, device_scale_factor=scale, color_scheme=theme, has_touch=touch, is_mobile=touch, timezone_id='Asia/Manila', reduced_motion='reduce')
    page = context.new_page()
    page.errors = []
    page.on('pageerror', lambda e: page.errors.append(str(e)))
    page.on('console', lambda m: page.errors.append(m.text) if m.type == 'error' and 'status of 4' not in m.text else None)
    page.goto(f'http://127.0.0.1:{home.port}/')
    page.fill('input[type=password]', PASSWORD)
    page.click('form button.main')
    page.wait_for_selector('.frame')
    if axe:
        page.axe = open(axe).read()
    return page


def look(page, name, found):
    for line in page.evaluate(LOOK):
        found.setdefault(line, []).append(name)
    if getattr(page, 'axe', None):
        # The P of the logo is a drawing, so that one rule does not find "orchlight" in "Porchlight".
        page.evaluate(page.axe)
        for v in page.evaluate("axe.run({resultTypes: ['violations'], rules: {'label-content-name-mismatch': {enabled: false}}}).then(r => r.violations.map(v => [v.id, v.impact, v.nodes.slice(0, 3).map(n => n.target.join(' ') + ' ' + (n.any[0]?.message || '').slice(0, 120))]))"):
            for node in v[2]:
                found.setdefault(f'axe {v[0]} ({v[1]}): {node}', []).append(name)
    while page.errors:
        found.setdefault('error: ' + page.errors.pop()[:200], []).append(name)


def main(binary, folder, axe=None):
    os.makedirs(folder, exist_ok=True)
    home, found = Home(binary, 8061, 20000), {}
    try:
        home.world()
        home.start()
        home.furnish()
        home.ok('POST', '/api/share')
        home.ok('PATCH', '/api/share', {'on': True, 'title': 'Our home'})
        with sync_playwright() as p:
            browser = p.chromium.launch()
            for size in SIZES:
                for theme in ('dark', 'light'):
                    page = sign_in(browser, home, size, theme, axe)
                    for name, path in pages(home):
                        page.goto(f'http://127.0.0.1:{home.port}{path}')
                        page.wait_for_selector('main')
                        page.wait_for_timeout(450)
                        look(page, f'{size} {theme} {name}', found)
                        page.screenshot(path=f'{folder}/{name}-{size}-{theme}.png')
            browser.close()
    finally:
        home.close()
    for line, where in sorted(found.items()):
        print(f'{len(where):3d}  {line}   [{where[0]}]')
    print(len(found), 'finds')
    return len(found)


if __name__ == '__main__':
    sys.exit(1 if main(*sys.argv[1:4]) else 0)
