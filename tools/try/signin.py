"""Signs in with the code from the phone and with spare codes, also typed or pasted in the wrong box.

Run: python3 tools/try/signin.py ./porchlight
"""
import sys

from playwright.sync_api import sync_playwright

from attack import code_of
from home import PASSWORD, Home

bad = []


def ok(what, good, seen=''):
    print('ok  ' if good else 'WRONG', what, '' if good else seen)
    good or bad.append(what)


def main(binary):
    home = Home(binary, 8079, 26000)
    try:
        home.world()
        home.start()
        home.furnish(history=False)
        key = home.ok('POST', '/api/second', {'password': PASSWORD})['key']
        spare = home.ok('POST', '/api/second/code', {'code': code_of(key)})['spare']
        home.ok('POST', '/api/second/on')
        with sync_playwright() as p:
            browser = p.chromium.launch()

            def visitor():
                page = browser.new_context().new_page()
                page.set_default_timeout(4000)
                page.goto(f'http://127.0.0.1:{home.port}/')
                page.fill('input[type=password]', PASSWORD)
                page.click('form button.main')
                page.wait_for_selector('.code')
                return page

            def paste(page, text):
                page.locator('.code').focus()
                page.evaluate('t => document.execCommand("insertText", false, t)', text)

            page = visitor()
            page.locator('.code').press_sequentially('12ab3')
            ok('the box for digits takes only digits', page.input_value('.code') == '123', page.input_value('.code'))
            page.keyboard.press('Enter')
            ok('half a code is not sent', 'has 6 digits' in page.inner_text('main'))
            page.fill('.code', '')
            paste(page, spare[0])
            page.wait_for_timeout(200)
            ok('a spare code in the wrong box opens the right one', page.input_value('.code') == spare[0] and 'A spare code' in page.inner_text('h1'), page.input_value('.code'))
            page.keyboard.press('Enter')
            page.wait_for_selector('.frame')
            ok('and it signs in', True)

            page = visitor()
            page.click('text=I lost my phone')
            page.fill('.code', spare[1][:7])
            page.keyboard.press('Enter')
            ok('half a spare code is not sent', 'has 10 letters' in page.inner_text('main'))
            page.fill('.code', ' ' + spare[1].upper().replace('-', ' ') + ' ')
            page.keyboard.press('Enter')
            page.wait_for_selector('.frame')
            ok('big letters, a space in place of the line, and spaces around it', True)
            state = home.ok('GET', '/api/state')
            ok('two spare codes are gone, and no more', state['second']['left'] == 6, state['second'])

            page = visitor()
            for _ in range(35):  # the code from before was used already
                paste(page, code_of(key)[:3] + ' ' + code_of(key)[3:])
                page.wait_for_timeout(1000)
                if page.locator('.frame, .welcome').count():
                    break
                if page.locator('.code').count() == 0:
                    page = visitor()
                page.fill('.code', '')
                if 'used already' in page.inner_text('main'):
                    page.wait_for_timeout(9000)
            ok('the 6 digits with a space go by themselves', page.locator('.frame, .welcome').count() > 0, page.inner_text('body')[:200])
    finally:
        home.close()
    print(len(bad), 'finds')
    return len(bad)


if __name__ == '__main__':
    sys.exit(1 if main(*sys.argv[1:]) else 0)
