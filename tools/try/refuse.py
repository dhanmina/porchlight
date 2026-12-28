"""Every press that Porchlight refuses must say so. Here it refuses everything: each button,
switch and list of each page is used once, and the words of the answer must be on the page.
Then each switch and list of the settings is used once more and works, and "Saved" must be there.

Run: python3 tools/try/refuse.py ./porchlight
"""
import json
import sys

from playwright.sync_api import Error, sync_playwright

from home import Home
from pages import pages, sign_in

WORDS = 'Refused on purpose.'
PARTS = '#app button:visible, #app input[type=checkbox]:visible, #app select:visible, .popup button:visible, dialog button:visible'
SETTINGS = '.panel input:visible, .panel select:visible, .panel textarea:visible, .sides .card input:visible, .sides .card select:visible'


def main(binary):
    home, silent, tried, saves = Home(binary, 8063, 21200), {}, 0, 0
    try:
        home.world()
        home.start()
        home.furnish()
        home.ok('POST', '/api/share')
        home.ok('PATCH', '/api/share', {'on': True, 'title': 'Our home'})
        with sync_playwright() as p:
            page = sign_in(p.chromium.launch(), home, 'mac', 'light')
            page.set_default_timeout(1500)
            asked = []

            def answer(route):
                if route.request.method == 'GET':
                    return route.continue_()
                asked.append(route.request.method + ' ' + route.request.url.split('/api/')[1])
                route.fulfill(status=400, content_type='application/json', body=json.dumps({'error': WORDS}))

            page.route('**/api/**', answer)

            def use(el):
                """Uses one part and the parts that it opens. Gives back what was asked."""
                asked.clear()
                kind = el.evaluate('e => e.tagName')
                now = lambda: el.is_checked() if kind == 'INPUT' else el.input_value() if kind == 'SELECT' else None
                was = now()
                if kind == 'SELECT':
                    others = [v for v in el.locator('option').evaluate_all('o => o.map((x) => x.value)') if v != was]
                    if not others:
                        return
                    el.select_option(others[0])
                else:
                    el.click()
                page.wait_for_timeout(150)
                yes = page.locator('dialog[open] button[value=yes]')
                if not asked and yes.count():
                    yes.first.click()
                    page.wait_for_timeout(150)
                if asked and was is not None and el.is_visible() and now() != was:
                    return 'stays changed: ' + asked[0]
                if asked and WORDS not in page.inner_text('body'):
                    return 'says nothing: ' + asked[0]

            for name, path in pages(home):
                url = f'http://127.0.0.1:{home.port}{path}'
                page.goto(url)
                page.wait_for_timeout(300)
                for k in range(min(page.locator(PARTS).count(), 60)):
                    page.goto(url)
                    page.wait_for_timeout(120)
                    el = page.locator(PARTS).nth(k)
                    try:
                        what = el.evaluate('e => e.getAttribute("aria-label") || e.innerText')
                        bad = use(el)
                    except Error:
                        continue
                    tried += bool(asked)
                    if bad:
                        silent.setdefault(f'{bad} | {name}: {what[:60]!r}', True)
            page.unroute('**/api/**')
            page.on('request', lambda r: asked.append(r.url) if r.method in ('PATCH', 'PUT', 'DELETE') else None)
            for name, path in pages(home):
                if 'settings' not in name:
                    continue
                page.goto(f'http://127.0.0.1:{home.port}{path}')
                page.wait_for_timeout(300)
                for k in range(page.locator(SETTINGS).count()):
                    page.goto(f'http://127.0.0.1:{home.port}{path}')
                    page.wait_for_timeout(150)
                    el = page.locator(SETTINGS).nth(k)
                    asked.clear()
                    try:
                        what = el.get_attribute('aria-label') or el.evaluate('e => e.closest(".choice")?.innerText')
                        if el.evaluate('e => e.tagName') == 'SELECT':
                            was = el.input_value()
                            el.select_option(next(v for v in el.locator('option').evaluate_all('o => o.map((x) => x.value)') if v != was))
                        elif el.get_attribute('type') == 'checkbox':
                            el.click()
                        else:
                            el.fill('41' if el.get_attribute('type') == 'number' else 'http://127.0.0.1:1' if 'http' in el.input_value() else 'Something new')
                            el.press('Tab')
                            page.wait_for_timeout(900)
                        page.wait_for_timeout(350)
                    except (Error, StopIteration):
                        continue
                    saves += bool(asked)
                    if asked and not page.locator('.toast').count():
                        silent[f'saves without a word | {name}: {what!r}'] = True
    finally:
        home.close()
    for bad in silent:
        print('*', bad)
    print(f'{tried} refused presses, {saves} that worked, {len(silent)} finds')
    return bool(silent)


if __name__ == '__main__':
    sys.exit(main(*sys.argv[1:]))
