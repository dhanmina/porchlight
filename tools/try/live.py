"""Looks at what moves by itself: the cards, the Porch window while it is open, the list for quiet
hours, the note on the Overview, and the numbers of a graph under their names.

  python3 tools/try/live.py ./porchlight [folder for pictures] [lists, cards, share, tabs, graphs, or swipe]
"""
import os, sys, time
from playwright.sync_api import sync_playwright
from home import Home, PASSWORD
from pages import sign_in

PARTS = ('lists', 'cards', 'share', 'tabs', 'graphs', 'swipe')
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


def tabs(browser, address):
    """Tabs that were open while the owner turned the page off and on."""
    link = home.ok('GET', '/api/state')['settings']['share']['link']
    turn = lambda on: home.ok('PATCH', '/api/share', {'on': on})
    errors, there = [], 'This page is not here'

    def tab(path):
        page = browser.new_context(viewport={'width': 402, 'height': 780}).new_page()
        page.on('pageerror', lambda e: errors.append(str(e)))
        page.on('console', lambda m: errors.append(m.text) if 'Security' in m.text else None)
        page.goto(address + path)
        return page

    head = lambda page: page.inner_text('h1')
    turn(False)
    early, wrong = tab('/status/' + link), [tab(x) for x in ('/status/wrong', '/status/')]
    ok('it is off', head(early) == there, head(early))
    turn(True)
    until('opened while off, then on', lambda: head(early) != there and early.locator('li').count() > 3, 30)
    late = tab('/status/' + link)
    turn(False)
    until('opened while on, then off', lambda: head(late) == there and not late.locator('li').count(), 30)
    turn(True)
    until('and on again in the same tab', lambda: head(late) != there and late.locator('li').count() > 3 and late.locator('footer').count() == 1, 30)
    home.stop()
    early.wait_for_timeout(21000)
    ok('a wrong link never says that something was here', all(head(x) == there for x in wrong), [head(x) for x in wrong])
    home.start()
    ok('no errors in these tabs', not errors, errors)


def graphs(page, address, size):
    """Every graph answers to the mouse and to a tap."""
    phone = size == 'phone'
    dots, words = page.locator('svg.chart circle'), page.locator('svg.chart .reading')

    def at(chart, part):
        chart.scroll_into_view_if_needed()
        box = chart.bounding_box()
        place = box['x'] + box['width'] * part, box['y'] + box['height'] / 2
        (page.touchscreen.tap if phone else page.mouse.move)(*place)
        page.wait_for_timeout(150)

    def inside(name):
        out = page.evaluate("""() => [...document.querySelectorAll('svg.chart .reading')].filter(t => {
            const a = t.getBoundingClientRect(), b = t.closest('svg').getBoundingClientRect();
            return a.left < b.left - 1 || a.right > b.right + 1 || a.top < b.top - 1 || a.bottom > b.bottom + 1 }).length""")
        ok(f'{size}: {name}: the numbers are inside of the graph', not out, out)

    nas = home.ids['nas']
    for name, path, chart, lines in (
        ('Overview', '/', '.pin svg.chart', 2),
        ('server', '/thing/' + nas, '.graph svg.chart', 1),
        ('website', '/thing/' + home.ids['Jellyfin'], '.graph svg.chart', 1),
        ('compare', '/graphs/g1', '.compare svg.chart', 2),
        ('Graphs', '/graphs', '.graph-more svg.chart', 1),
    ):
        page.goto(address + path)
        if name == 'Graphs':
            page.locator('.graph-row').first.click()
        first = page.locator(chart).first
        first.locator('path').first.wait_for(state='attached')
        page.wait_for_timeout(500)
        tall = page.evaluate('document.body.scrollHeight')
        for part in (0.14, 0.45, 0.97):
            at(first, part)
            ok(f'{size}: {name}: a dot and a number on each line at {part}', dots.count() == words.count() == lines, (dots.count(), words.count()))
            inside(name)
            picture(page, f'graph-{size}-{name}-{part}')
        ok(f'{size}: {name}: nothing jumps', page.evaluate('document.body.scrollHeight') == tall, (tall, page.evaluate('document.body.scrollHeight')))
        ok(f'{size}: {name}: still the same page', page.url == address + path, page.url)
        if phone:
            page.touchscreen.tap(200, 5)
        else:
            page.mouse.move(2, 2)
        page.wait_for_timeout(150)
        ok(f'{size}: {name}: it ends', not dots.count() and not page.locator('.pointing').count())
    page.goto(address + '/')
    page.locator('.pin svg.chart path').first.wait_for(state='attached')
    page.wait_for_timeout(500)
    if phone:
        at(page.locator('.pin svg.chart').first, 0.5)
        page.wait_for_timeout(8000)
        ok('phone: it stays after a tap', dots.count() == 2)
        page.wait_for_timeout(2500)
        ok('phone: and goes after 10 seconds', not dots.count())
    ok(f'{size}: a long press marks nothing', page.locator('.pin svg.chart').first.evaluate("e => getComputedStyle(e).userSelect") == 'none')
    page.locator('.pin-title').first.click()
    until(f'{size}: the title opens the graph', lambda: page.url == address + '/graphs/g1')


def swipe(page):
    finger = page.context.new_cdp_session(page)
    show = "import('/toast.js').then(m => { window.undone = 0; m.tell({title: 'A card', undo: async () => { window.undone++; } }) })"
    card = page.locator('.toast')

    def push(x, y, start=None):
        page.evaluate(show)
        card.wait_for()
        page.wait_for_timeout(300)
        box = (start or card).bounding_box()
        a, b = box['x'] + box['width'] / 2, box['y'] + box['height'] / 2
        send = lambda kind, *at: finger.send('Input.dispatchTouchEvent', {'type': kind, 'touchPoints': [dict(x=at[0], y=at[1])] if at else []})
        send('touchStart', a, b)
        for i in range(1, 9):
            send('touchMove', a + x * i / 8, b + y * i / 8)
            page.wait_for_timeout(16)
        send('touchEnd')
        page.wait_for_timeout(500)

    for name, x, y in (('right', 120, 5), ('left', -120, 5), ('up', 4, -60)):
        push(x, y)
        ok(f'a card goes away {name}', not card.count())
    push(120, 0, page.locator('.toast .link'))
    ok('from "Undo" too, and that is no press', not card.count() and page.evaluate('window.undone') == 0)
    push(25, 0)
    ok('a small push does nothing', card.count() == 1 and card.evaluate('e => e.style.transform') == '')
    card.locator('.link').tap()
    until('and "Undo" still works', lambda: page.evaluate('window.undone') == 1)
    card.first.wait_for()
    card.first.tap()
    until('a tap closes it', lambda: not card.count())
    push(0, 3)
    ok('a tap that moves a little too', not card.count())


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
        for size in ('mac', 'phone') if 'graphs' in ONLY else ():
            page = sign_in(browser, home, size, 'light')
            graphs(page, address, size)
            ok(f'{size}: no errors with the graphs', not page.errors, page.errors)
            page.close()
        if 'swipe' in ONLY:
            page = sign_in(browser, home, 'phone', 'light')
            page.emulate_media(reduced_motion='no-preference')
            swipe(page)
            page.close()
        if 'tabs' in ONLY:
            tabs(browser, address)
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
