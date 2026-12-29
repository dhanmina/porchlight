"""Looks at what moves by itself: the cards, the page to share while it is open, the list for quiet
hours, the note on the Overview, and the numbers of a graph under their names.

  python3 tools/try/live.py ./porchlight [folder for pictures] [lists, cards, or share]
"""
import os, sys, time
from playwright.sync_api import sync_playwright
from home import Home, PASSWORD
from pages import sign_in

PARTS = ('lists', 'cards', 'share')
ONLY = sys.argv[3:] or PARTS
home, bad = Home(sys.argv[1], 8195 + PARTS.index(ONLY[0]), 24000 + 1000 * PARTS.index(ONLY[0])), []
OUT = sys.argv[2] if len(sys.argv) > 2 else ''


def ok(what, good, seen=''):
    print('ok   ' if good else 'WRONG', what, '' if good else str(seen)[:400], flush=True)
    good or bad.append(what)


def picture(page, name):
    if OUT:
        os.makedirs(OUT, exist_ok=True)
        page.screenshot(path=f'{OUT}/{name}.png')


def until(what, test, seconds=20):
    end = time.time() + seconds
    while time.time() < end:
        try:
            if test():
                return ok(what, True)
        except Exception:
            pass
        time.sleep(0.25)
    ok(what, False, 'it did not happen')


def loud(page, address, size):
    page.goto(address + '/settings/quiet')
    page.get_by_role('button', name='Choose', exact=True).click()
    count = len(home.ok('GET', '/api/state')['things'])
    kept = lambda: home.ok('GET', '/api/state')['settings']['quiet']['loud']
    picture(page, f'loud-{size}')
    page.get_by_role('button', name='Choose all').click()
    until(f'{size}: all of them', lambda: len(kept()) == count)
    page.locator('.loud-list .switch').first.click()
    until(f'{size}: one less', lambda: len(kept()) == count - 1)
    page.locator('.toast').get_by_role('button', name='Undo').click()
    until(f'{size}: Undo goes back to before the first change', lambda: kept() == [])
    page.fill('.search input', 'med')
    page.get_by_role('button', name='Choose all').click()
    until(f'{size}: only what is seen', lambda: kept() == [home.ids['media']])
    page.fill('.search input', '')
    page.get_by_role('button', name='Chosen').click()
    ok(f'{size}: the chosen ones', page.locator('.loud-list .found').count() == 1)
    page.get_by_role('button', name='Choose none').click()
    until(f'{size}: none', lambda: kept() == [])
    page.locator('.inside .back').click()
    page.wait_for_timeout(400)
    ok(f'{size}: it says so', 'Nothing. All messages come without a sound.' in page.inner_text('main'), page.inner_text('main'))


def cards(page, address):
    page.goto(address + '/settings/alerts')
    page.wait_for_selector('.has-room')
    page.evaluate("document.querySelector('.has-room').scrollTo(0, 99999)")
    last = page.locator('.sides > .card .choice').last
    last.locator('select').select_option('2')
    page.wait_for_selector('.toast')
    page.wait_for_timeout(400)
    page.evaluate("document.querySelector('.has-room').scrollTo(0, 99999)")
    row, card = page.locator('.sides > .card .choice').last.bounding_box(), page.locator('.toast').bounding_box()
    ok('a card does not cover the last row', row['y'] + row['height'] <= card['y'], (row, card))
    picture(page, 'card-last-row')
    # It fades, and the mouse brings it back.
    fades = "Boolean(document.querySelector('.toast')?.getAnimations().some(a => a.effect.getTiming().duration === 300))"
    end = time.time() + 12
    while time.time() < end and not page.evaluate(fades):
        time.sleep(0.02)
    ok('it fades', time.time() < end)
    page.mouse.move(card['x'] + 40, card['y'] + 20)
    page.wait_for_timeout(900)
    ok('the mouse brings a card back', page.locator('.toast').count() == 1 and page.locator('.toast').evaluate('e => getComputedStyle(e).opacity') == '1')
    page.locator('.toast').get_by_role('button', name='Undo').click()
    until('and Undo still works', lambda: home.ok('GET', '/api/state')['settings']['alerts']['backup'] == 8)
    page.mouse.move(5, 5)
    until('it goes', lambda: page.locator('.toast').count() == 0)


def compare(page, address, size):
    page.goto(address + '/graphs/g1')
    page.get_by_role('button', name='Day', exact=True).click()
    page.wait_for_timeout(700)
    ok(f'{size}: a look at another time saves nothing', home.ok('GET', '/api/state')['settings']['graphs'][0]['range'] == 'week')
    box = page.locator('.compare svg.chart').bounding_box()
    for part in (0.2, 0.5, 0.88):
        if size == 'mac':
            page.mouse.move(box['x'] + box['width'] * part, box['y'] + 60)
        else:
            page.touchscreen.tap(box['x'] + box['width'] * part, box['y'] + 60)
        page.wait_for_timeout(150)
        sides = page.evaluate("[...document.querySelectorAll('.name-row')].map(r => [...r.children].slice(1).map(c => Math.round(c.getBoundingClientRect().right)))")
        ok(f'{size}: each number is under its name at {part}', len({tuple(x) for x in sides}) == 1 and len(sides) == 3, sides)
    picture(page, f'compare-{size}')


def shared(browser, address):
    link = home.ok('GET', '/api/state')['settings']['share']['link']
    page = browser.new_context(viewport={'width': 402, 'height': 780}, color_scheme='dark').new_page()
    errors = []
    page.on('pageerror', lambda e: errors.append(str(e)))
    page.on('console', lambda m: errors.append(m.text) if 'Security' in m.text else None)
    page.goto(address + '/status/' + link)
    page.evaluate('window.same = true')
    home.ok('PATCH', '/api/share', {'note': '<b>Back at 5</b>', 'until': 0})
    until('a new note arrives by itself, as text', lambda: page.inner_text('.note') == '<b>Back at 5</b>', 25)
    ok('without loading the page again', page.evaluate('window.same'))
    home.stop()
    until('Porchlight is off, and the page says so', lambda: page.inner_text('h1').startswith('Not reachable. This is how it was at '), 40)
    ok('the old names are still there', page.locator('li').count() > 3)
    picture(page, 'share-lost')
    home.start()
    until('it is back', lambda: 'Not reachable' not in page.inner_text('h1') and not page.locator('.lost').count(), 25)
    home.ok('PATCH', '/api/share', {'on': False})
    until('the owner took it away, and nothing stays', lambda: page.inner_text('h1') == 'This page is not here' and page.locator('li').count() == 0, 25)
    picture(page, 'share-gone')
    ok('no errors there', not errors, errors)
    page.close()


def note(page, address):
    home.ok('PATCH', '/api/share', {'on': True, 'note': ''})
    until('something is down', lambda: home.ok('GET', '/api/state')['problems'], 100)
    page.goto(address + '/')
    page.get_by_role('button', name='Write a note').click()
    page.fill('.note-here textarea', 'I am working on it')
    page.wait_for_timeout(11000)  # the page draws itself again under it
    ok('what you type stays', page.input_value('.note-here textarea') == 'I am working on it' and page.evaluate("document.activeElement.tagName") == 'TEXTAREA')
    picture(page, 'note')
    page.get_by_role('button', name='Put it on the page').click()
    until('the note is on the page', lambda: home.ok('GET', '/api/state')['settings']['share']['note'] == 'I am working on it')
    page.locator('.problem').get_by_role('button', name='I know').first.click()
    until('the big card leaves the top', lambda: page.locator('section.problem').count() == 0)
    words = page.inner_text('main')
    ok('the row says it, and never that everything works', 'Down, you know' in words and 'Everything is working' not in words, words)
    ok('the line at the top', page.inner_text('.calm h1') == 'Jellyfin is down, and you know it.', page.inner_text('.calm h1'))
    ok('the light stays red', page.locator('.logo[data-mood=off]').count() == 1)
    picture(page, 'known')
    page.goto(address + '/thing/' + home.ids['Jellyfin'])
    page.get_by_role('button', name='Tell me again').click()
    until('the messages come again', lambda: 'know' in home.ok('GET', '/api/state')['problems'][0]['choices'] or 'undo' not in home.ok('GET', '/api/state')['problems'][0]['choices'])


try:
    home.world()
    home.start()
    home.furnish()
    home.ok('POST', '/api/share')
    home.ok('PATCH', '/api/share', {'on': True, 'title': 'Our home'})
    i = home.ids
    home.ok('PATCH', '/api/settings', {'quiet': {'on': True}, 'graphs': [{'id': 'g1', 'what': 'memory', 'range': 'week', 'things': [i['media'], i['nas']], 'warn': False, 'side': 'above', 'limit': 0, 'pin': True}]})
    address = f'http://127.0.0.1:{home.port}'
    with sync_playwright() as p:
        browser = p.chromium.launch()
        for size in ('mac', 'phone') if 'lists' in ONLY else ():
            page = sign_in(browser, home, size, 'dark')
            loud(page, address, size)
            compare(page, address, size)
            ok(f'{size}: no errors', not page.errors, page.errors)
            page.close()
        context = browser.new_context(viewport={'width': 1452, 'height': 770}, color_scheme='light')
        page = context.new_page()  # here things may move
        page.goto(address)
        page.fill('input[type=password]', PASSWORD)
        page.click('form button.main')
        page.wait_for_selector('.frame')
        if 'cards' in ONLY:
            cards(page, address)
        if 'share' in ONLY:
            home.off.add('Jellyfin')
            shared(browser, address)
            note(page, address)
finally:
    home.close()
print(len(bad), 'finds', bad)
sys.exit(bool(bad))
