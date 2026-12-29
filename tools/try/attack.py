"""Attacks a pretend Porchlight like a stranger would, and damages its files.

  python3 attack.py ./porchlight
"""
import base64, concurrent.futures, hashlib, hmac, http.client, json, os, re, signal, socket, stat, struct, subprocess, sys, time
from home import Home, PASSWORD

bad = []


def ok(what, good, seen=''):
    print('ok  ' if good else 'HOLE', what, '' if good else str(seen)[:300], flush=True)
    good or bad.append(what)


def raw(home, method, path, body=None, headers=None, source='127.0.0.9'):
    """A visitor from another address, without a sign-in."""
    line = http.client.HTTPConnection('127.0.0.1', home.port, timeout=30, source_address=(source, 0))
    line.request(method, path, json.dumps(body) if isinstance(body, (dict, list)) else body, headers or {})
    answer = line.getresponse()
    return answer.status, answer.read().decode('utf8', 'replace')


def guess(home, password, source='127.0.0.9'):
    return raw(home, 'POST', '/api/login', {'password': password}, source=source)[0]


def guesses(home):
    with concurrent.futures.ThreadPoolExecutor(150) as pool:
        codes = list(pool.map(lambda i: guess(home, f'guess {i}'), range(150)))
    ok('at most 8 of 150 guesses at once', codes.count(400) + codes.count(401) <= 8, codes)
    ok('the owner gets in from another device', guess(home, PASSWORD, '127.0.0.10') == 200)
    ok('no sign-in without the right cookie', raw(home, 'GET', '/api/state', headers={'Cookie': 'porchlight=x'})[0] == 401)


def websites(home):
    mine = {'Cookie': 'porchlight=' + home.cookie}
    for more in ({'Origin': 'http://evil.example'}, {'Sec-Fetch-Site': 'cross-site'}, {'Origin': 'null'}):
        code = raw(home, 'POST', '/api/pause', {'thing': '', 'until': -1}, mine | more)[0]
        ok(f'another website cannot press for you {more}', code == 403, code)
    for path in ('/api/state', '/'):
        line = http.client.HTTPConnection('127.0.0.1', home.port)
        line.request('GET', path)
        policy = line.getresponse().getheader('Content-Security-Policy') or ''
        ok(f'{path} cannot be framed or run foreign code', "frame-ancestors 'none'" in policy and "default-src 'self'" in policy, policy)


def servers(home):
    key = home.key
    ok('a wrong key says nothing', raw(home, 'POST', '/api/report', {'cpu': 1}, {'Authorization': 'Bearer no'})[0] == 401)
    code, text = raw(home, 'GET', '/script/' + key, headers={'Host': '$(reboot)'})
    ok('a strange address does not get into the script', code == 404 and 'reboot' not in text, text)
    big = [{'id': f'd{i}', 'name': '<img src=x onerror=alert(1)>' * 3, 'kind': 'hdd', 'used': 1, 'total': 2} for i in range(8000)]
    code = raw(home, 'POST', '/api/report', {'script': 3, 'cpu': 1e300, 'memory': -5, 'drives': big}, {'Authorization': 'Bearer ' + key})[0]
    ok('a server with 8,000 strange drives does no harm', code in (200, 400), code)
    code = raw(home, 'POST', '/api/health', 'x' * 1_000_000, {'Authorization': 'Bearer ' + key, 'X-Drive': 'd1'})[0]
    ok('too much text about a drive is refused', code == 400, code)
    home.report()
    time.sleep(1)
    ok('and the page still works', home.call('GET', '/api/state')[0] == 200)


def slow(home):
    files = f'/proc/{home.process.pid}/fd'
    first, open_ = len(os.listdir(files)), []
    for _ in range(400):
        s = socket.create_connection(('127.0.0.1', home.port), source_address=('127.0.0.11', 0))
        s.send(b'POST /api/login HTTP/1.1\r\nHost: x\r\nContent-Length: 1000\r\n\r\n{')
        open_.append(s)
    time.sleep(1)
    ok('one slow visitor does not block others', raw(home, 'GET', '/api/hello', source='127.0.0.12')[0] == 200)
    time.sleep(33)
    ok('slow ones are closed', len(os.listdir(files)) - first < 10, len(os.listdir(files)) - first)
    for s in open_:
        s.close()


def log(home):
    raw(home, 'GET', '/api/nothing%0a2026-12-28%20error%20fake')
    home.stop()
    text = open(home.dir + '.log').read()
    secrets = json.load(open(home.dir + '/secrets.json'))
    words = [secrets['telegram'], secrets['proxmox'] + '!', secrets['updateKey'], *secrets['reports'].values(), PASSWORD]
    ok('no secret in the log', not any(len(w) > 5 and w in text for w in words))
    ok('wrong passwords are in the log', 'wrong password from 127.0.0.9' in text)
    ok('nobody can write lines into the log', '\n2026-12-28 error fake' not in text)
    ok('no crash', 'panic' not in text and 'fatal error' not in text)


def files(home):
    open_ = [f for f in os.listdir(home.dir) if stat.S_IMODE(os.stat(os.path.join(home.dir, f)).st_mode) & 0o077]
    ok('only the owner can read the files', not open_, open_)
    path = lambda name: os.path.join(home.dir, name)
    os.remove(path('secrets.json'))
    home.start()
    ok('a lost file comes back from the spare one', home.call('GET', '/api/state')[0] == 200)
    home.stop()
    for name in ('secrets.json', 'secrets.json.spare'):
        os.remove(path(name))
    home.start()
    ok('without passwords the door stays closed', raw(home, 'POST', '/api/start', {'password': 'a thief comes in here'})[0] == 403)
    subprocess.run([home.binary, '-data', home.dir, 'password'], input='the owner is back again\n', text=True, capture_output=True)
    ok('the owner comes back with the command', guess(home, 'the owner is back again', '127.0.0.13') == 200)
    home.stop()
    open(path('settings.json'), 'w').write('{"things":[')
    home.start()
    ok('damaged settings come from the spare file', raw(home, 'GET', '/healthz')[0] == 200)
    home.stop()
    open(path('history.db'), 'r+b').write(b'x' * 5000)
    home.start()
    ok('a damaged history does not stop it', raw(home, 'GET', '/healthz')[0] == 200)


def shared(home):
    """The page for others: closed until it is on, and nothing on it that nobody should know."""
    home.ok('POST', '/api/share')
    link = home.ok('GET', '/api/state')['settings']['share']['link']
    page = '/status/' + link
    ok('the page to share is closed at first', raw(home, 'GET', page)[0] == 404)
    home.ok('PATCH', '/api/share', {'on': True, 'title': '<script>x</script>', 'note': '"><img src=x onerror=alert(1)>'})
    code, text = raw(home, 'GET', page)[:2]
    ok('it is open when it is on', code == 200, code)
    # One script is ours, and the browser runs nothing else.
    ok('nothing typed there becomes code', text.count('<script') == 1 and '<script>x' not in text and '<img' not in text, text)
    ok('no address or port on it', not re.search(r'\b\d+\.\d+\.\d+\.\d+\b|:\d{4}\b', text.split('</style>')[1]), text[-900:])
    for wrong in ('/status/', '/status/' + link[:-1], page + '/..', page + '%00', '/status/' + 'a' * 4000, '/status/' + link.upper()):
        ok(f'no page at {wrong[:30]}', raw(home, 'GET', wrong)[0] in (301, 307, 400, 404), wrong[:60])
    ok('nobody can write to it', raw(home, 'POST', page)[0] in (403, 404, 405))
    home.ok('PATCH', '/api/share', {'on': False})
    ok('closed again at once', raw(home, 'GET', page)[0] == 404)


def second(home):
    """With the password alone nobody gets in, and codes cannot be tried without an end."""
    key = home.ok('POST', '/api/second', {'password': PASSWORD})['key']
    home.ok('POST', '/api/second/code', {'code': code_of(key)})
    home.ok('POST', '/api/second/on')
    answer = json.loads(raw(home, 'POST', '/api/login', {'password': PASSWORD}, source='127.0.0.20')[1])
    ok('the password gives only a ticket', list(answer) == ['ticket'], answer)
    ok('a ticket is not a cookie', raw(home, 'GET', '/api/state', headers={'Cookie': 'porchlight=' + answer['ticket']})[0] == 401)
    ok('a code that was used already does not work', raw(home, 'POST', '/api/login/code', {'ticket': answer['ticket'], 'code': code_of(key)}, source='127.0.0.20')[0] == 400)
    with concurrent.futures.ThreadPoolExecutor(40) as pool:
        codes = list(pool.map(lambda n: raw(home, 'POST', '/api/login/code', {'ticket': answer['ticket'], 'code': f'{n:06d}'}, source=f'127.0.1.{n + 1}')[0], range(150)))
    ok('at most 5 codes for one password', codes.count(400) <= 5 and codes.count(200) == 0, codes)
    tried = 0
    for n in range(12):
        got = raw(home, 'POST', '/api/login', {'password': PASSWORD}, source=f'127.0.2.{n + 1}')
        ticket = json.loads(got[1]).get('ticket')
        for x in range(5):
            tried += raw(home, 'POST', '/api/login/code', {'ticket': ticket, 'code': f'{x:06d}'}, source=f'127.0.2.{n + 1}')[0] == 400
    ok('at most 20 wrong codes a day', tried <= 20, tried)
    ok('the owner is still signed in', home.call('GET', '/api/state')[0] == 200)


def code_of(key):
    digest = hmac.new(base64.b32decode(key), struct.pack('>Q', int(time.time()) // 30), hashlib.sha1).digest()
    at = digest[-1] & 15
    return '%06d' % ((struct.unpack('>I', digest[at:at + 4])[0] & 0x7FFFFFFF) % 10**6)


def power(home, times=25):
    """Cuts the power in the middle of saving, again and again."""
    subprocess.run([home.binary, '-data', home.dir, 'password'], input=PASSWORD + '\n', text=True, capture_output=True)
    assert home.call('POST', '/api/login', {'password': PASSWORD})[0] == 200
    lost = 0
    for n in range(times):
        with concurrent.futures.ThreadPoolExecutor(4) as pool:
            for i in range(12):
                pool.submit(lambda i=i: home.call('PATCH', '/api/settings', {'alerts': {'disk': 50 + i}}))
            time.sleep(0.004 * n)
            home.process.send_signal(signal.SIGKILL)
        home.process.wait()
        home.start()
        code, state = home.call('GET', '/api/state')
        lost += code != 200 or not 50 <= state['settings']['alerts']['disk'] <= 85
    ok(f'{times} power cuts while it saves lose nothing', lost == 0, lost)


def main(binary):
    home = Home(binary, 8064, 23000)
    try:
        home.world()
        home.start()
        home.furnish(history=False)
        for part in (guesses, websites, servers, shared, second, slow, log, files, power):
            part(home)
    finally:
        home.close()
    print(len(bad), 'holes')
    return len(bad)


if __name__ == '__main__':
    sys.exit(1 if main(sys.argv[1]) else 0)
