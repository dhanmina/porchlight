"""Changes each box, list and switch of the settings, reads the card, and presses "Undo". The card
must have the name of what was changed, and after "Undo" Porchlight must know the same as before.
Each one is changed twice, and "Undo" goes back to before the first change.

Run: python3 tools/try/undo.py ./porchlight [mac or phone]
"""
import sys
from playwright.sync_api import sync_playwright
from home import Home
from pages import sign_in

ONLY = sys.argv[2:]  # mac or phone, so that both can run side by side
FIELDS = 'main .field:not([type=text]):not([type=password]):visible, main .switch:visible, main .line input.field:visible, main textarea:visible'


def known(home):
    s = home.ok('GET', '/api/state')
    keep = ('id', 'name', 'about', 'address', 'runsOn', 'expect', 'okayOff', 'fix', 'hidden', 'own', 'ownDrives', 'mainDrive')
    things = [{k: t.get(k) or None for k in keep if k != 'own'} | {'own': {k: v for k, v in (t.get('own') or {}).items() if v is not None}} for t in s['things']]
    settings = {k: v for k, v in s['settings'].items() if k not in ('found', 'docker', 'seen')}
    settings['quiet'] = settings['quiet'] | {'loud': sorted(settings['quiet']['loud'])}
    if settings.get('share'):
        settings['share'] = settings['share'] | {'things': sorted((x['id'], x.get('name') or '') for x in settings['share']['things'])}
    return {'things': things, 'settings': settings}


def change(field, nth=0):
    kind = field.evaluate("e => e.type")
    if kind == 'checkbox':
        field.click()
    elif kind == 'select-one':
        now = field.input_value()
        values = field.evaluate("e => [...e.options].filter(o => !o.disabled).map(o => o.value)")
        other = [v for v in values if v != now]
        other = other[nth % len(other):] if other else other
        if not other or 'words' in values and now != 'any' and other[0] == 'words':
            return False
        field.select_option(other[0])
    elif kind == 'number':
        field.fill(str(int(field.input_value()) - 3))
        field.blur()
    elif kind in ('text', 'textarea'):
        field.fill(f'http://127.0.0.1:{9 + nth}' if field.input_value().startswith('http') else 'Something else' + ' again' * nth)
        field.blur()
    else:
        return False
    return True


def main():
    home, finds, done, twice = Home(sys.argv[1], 8190 + ONLY.count('phone'), 21000 + 1000 * ONLY.count('phone')), [], 0, 0
    try:
        home.world()
        home.start()
        home.furnish()
        home.ok('POST', '/api/share')
        i = home.ids
        pages = ['/settings/' + x for x in ('alerts', 'quiet', 'overview', 'look', 'checks', 'updates')] + [f'/thing/{i[x]}/settings' for x in ('nas', 'Jellyfin', 'media')]
        with sync_playwright() as p:
            browser = p.chromium.launch()
            for size in ONLY or ('mac', 'phone'):
                page = sign_in(browser, home, size, 'dark')
                page.set_default_timeout(5000)
                for path in pages:
                    page.goto(f'http://127.0.0.1:{home.port}{path}')
                    page.wait_for_timeout(500)
                    for n in range(page.locator(FIELDS).count()):
                        page.goto(f'http://127.0.0.1:{home.port}{path}')
                        page.wait_for_timeout(400)
                        field = page.locator(FIELDS).nth(n)
                        name = field.evaluate("e => e.dataset.name || e.closest('.choice')?.querySelector('.strong')?.textContent || e.closest('.mover')?.querySelector('span')?.textContent || e.getAttribute('aria-label')")
                        before = known(home)
                        field.evaluate("e => e.scrollIntoView({block: 'center'})")
                        if not change(field):
                            continue
                        where = f'{size} {path} "{name}"'
                        try:
                            card = page.locator('.toast').last
                            card.wait_for()
                            # A second change right after it: "Undo" goes back to before the first one.
                            middle, again = known(home), page.locator(FIELDS).nth(n)
                            for _ in range(20):
                                if middle != before:
                                    break
                                page.wait_for_timeout(100)
                                middle = known(home)
                            page.wait_for_timeout(150)
                            again.evaluate("e => e.scrollIntoView({block: 'center'})")
                            if change(again, 1):
                                page.wait_for_timeout(1300 if again.evaluate("e => e.type") == 'number' else 350)
                                card = page.locator('.toast').last
                                card.wait_for()
                                if known(home) == before:
                                    # It is like before, so there is nothing to take back.
                                    if card.get_by_role('button', name='Undo').count():
                                        finds.append(f'{where}: like before, but the card has Undo')
                                    if not change(page.locator(FIELDS).nth(n)):
                                        continue
                                    page.wait_for_timeout(350)
                                    card = page.locator('.toast').last
                                else:
                                    twice += 1
                            words = card.inner_text()
                            if name.lower() not in words.lower() and name not in ('On the Overview', 'On the page to share'):
                                finds.append(f'{where}: the card says {words!r}')
                            if known(home) == before:
                                finds.append(f'{where}: a card, but nothing changed')
                            undo = card.get_by_role('button', name='Undo')
                            if not undo.count():
                                if 'page to share' not in name:
                                    finds.append(f'{where}: no Undo')
                                continue
                            undo.click()
                            page.wait_for_timeout(700)
                            after = known(home)
                            if after != before:
                                finds.append(f'{where}: Undo gave {[(k, before[k], after[k]) for k in before if before[k] != after[k]]}'[:400])
                            words = page.locator('.toast').last.inner_text()
                            if 'Like before' not in words:
                                finds.append(f'{where}: after Undo it says {words!r}')
                            done += 1
                        except Exception as e:
                            finds.append(f'{where}: {str(e)[:160]}')
                finds.extend(page.errors)
    finally:
        home.close()
    print('\n'.join(finds))
    print(f'{done} changes taken back, {twice} of them after two changes, {len(finds)} finds')
    sys.exit(bool(finds))


main()
