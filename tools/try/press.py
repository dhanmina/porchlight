"""Presses random buttons in random order on a Mac and an iPhone, while things in the home go
down and come back. After every press the page must be whole: no error, no sideways scrolling,
no empty page, no strange words.

  python3 press.py ./porchlight [seconds] [seed]
"""
import random, sys, time
from playwright.sync_api import sync_playwright, Error
from home import Home
from pages import sign_in, SIZES

NOT = ('Sign out', 'Change password', 'Disconnect', 'Use another bot', 'github.com')
CHECK = """() => {
  const main = document.querySelector('main'), out = [];
  if (!main || !main.textContent.trim()) out.push('the page is empty');
  if (document.documentElement.scrollWidth > innerWidth) out.push('sideways by ' + (document.documentElement.scrollWidth - innerWidth));
  const words = document.body.innerText.match(/.{0,20}(undefined|NaN|\\[object|Invalid Date|\\bnull\\b).{0,20}/);
  if (words) out.push('strange words: ' + words[0]);
  return out;
}"""
ALL = "a[href], button, select, input, textarea, summary, [tabindex='0']"
WORDS = ['', 'a', 'Movies and music', 'x' * 60, '<b>hi</b>', '😀', '-5', '0', '101', '85', '1e9', 'http://127.0.0.1:1']


PICK = """([all, x]) => {
  const box = document.querySelector('dialog[open]') || document.body;
  const list = [...box.querySelectorAll(all)].filter((e) => !e.disabled && e.checkVisibility() && e.getBoundingClientRect().width);
  const el = list[Math.floor(x * list.length)];
  document.querySelector('[data-press]')?.removeAttribute('data-press');
  if (!el) return '';
  el.setAttribute('data-press', '');
  const words = el.getAttribute('aria-label') || el.textContent || el.type || '';
  return el.tagName.toLowerCase() + ' ' + words.trim().replace(/\\s+/g, ' ').slice(0, 60) + ' ' + (el.getAttribute('href') || '');
}"""


def press(page, r):
    name = page.evaluate(PICK, [ALL, r.random()])
    if not name or any(x in name for x in NOT):
        return ''
    el = page.locator('[data-press]')
    kind = name.split(' ')[0]
    if kind == 'select':
        options = el.locator('option').evaluate_all('o => o.map(x => x.value)')
        el.select_option(r.choice(options), timeout=1500)
    elif kind in ('input', 'textarea') and el.get_attribute('type') not in ('checkbox', 'radio', 'color', 'file'):
        el.fill(r.choice(WORDS), timeout=1500)
        if r.random() < 0.6:
            el.press('Enter', timeout=1500)
    elif kind == 'input' and el.get_attribute('type') in ('color', 'file'):
        return ''
    else:
        el.click(timeout=1500)
    return name


def main(binary, seconds=120, seed=1):
    r, found, steps = random.Random(seed), {}, 0
    home = Home(binary, 8062, 21000)
    try:
        home.world()
        home.start()
        home.furnish()
        home.ok('POST', '/api/share')
        home.ok('PATCH', '/api/share', {'on': True, 'title': 'Our home'})
        home.ok('PATCH', '/api/settings', {'often': 10})
        with sync_playwright() as p:
            browser = p.chromium.launch()
            end = time.time() + seconds
            pages = [sign_in(browser, home, size, r.choice(['dark', 'light'])) for size in SIZES]
            for page in pages:
                page.set_default_timeout(3000)
                page.trail = []
            while time.time() < end:
                page = r.choice(pages)
                if r.random() < 0.03:
                    home.off ^= {r.choice(['media', 'Jellyfin', 'nas', 'pve', 'apps', 'telegram'])}
                try:
                    what = r.random()
                    if what < 0.05 and page.evaluate('history.state?.n || 0') > 0:
                        page.go_back(timeout=3000)
                        name = 'back'
                    elif what < 0.08:
                        page.reload()
                        name = 'reload'
                    elif what < 0.1:
                        page.goto(f'http://127.0.0.1:{home.port}/')
                        name = 'overview'
                    else:
                        name = press(page, r)
                except Error as e:
                    name = '' if 'Timeout' in str(e) or 'not attached' in str(e) or 'context was destroyed' in str(e) else 'failed ' + str(e)[:80]
                if not name:
                    continue
                steps += 1
                page.trail = page.trail[-5:] + [name]
                page.wait_for_timeout(120)
                try:
                    wrong = page.evaluate(CHECK)
                    if wrong and 'the page is empty' in wrong:
                        page.wait_for_timeout(900)
                        wrong = page.evaluate(CHECK)
                except Error:
                    wrong = []
                while page.errors:
                    wrong.append('error: ' + page.errors.pop()[:200])
                for line in wrong:
                    if line not in found:
                        found[line] = (page.url, page.trail)
                        page.screenshot(path=f'/tmp/press-{seed}-{len(found)}.png')
            browser.close()
        assert home.process.poll() is None, 'Porchlight stopped'
        log = open(home.dir + '.log').read()
        for line in log.split('\n'):
            if ' error ' in line or 'panic' in line:
                found.setdefault('log: ' + line, ('', []))
    finally:
        home.close()
    for line, (url, trail) in found.items():
        print('*', line, '\n   ', url, '\n   ', ' > '.join(trail))
    print(f'{steps} presses, {len(found)} finds')
    return len(found)


if __name__ == '__main__':
    a = sys.argv
    sys.exit(1 if main(a[1], int(a[2]) if len(a) > 2 else 120, int(a[3]) if len(a) > 3 else 1) else 0)
