"""Data from every old version must open in this one, and the version before must still start
after it, because an update can go back.

  python3 old.py ./porchlight [v1.9 v1.14 ...]      builds the old ones from their git tags
"""
import http.client, json, os, shutil, subprocess, sys, tempfile, time

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
PASSWORD = 'blue mango tree 12 lamp'


def build(tag, folder):
    out = os.path.join(folder, tag)
    if not os.path.exists(out):
        tree = tempfile.mkdtemp()
        subprocess.run(['git', '-C', ROOT, 'worktree', 'add', '-f', '--detach', tree, tag], check=True, capture_output=True)
        try:
            subprocess.run(['go', 'build', '-o', out, '.'], cwd=tree, check=True)
        finally:
            subprocess.run(['git', '-C', ROOT, 'worktree', 'remove', '--force', tree], check=True, capture_output=True)
    return out


class One:
    def __init__(self, binary, data, port=8071):
        self.port, self.cookie = port, None
        self.log = open(data + '.log', 'a+')
        env = dict(os.environ, PORCHLIGHT_REGISTRY='http://127.0.0.1:1', PORCHLIGHT_NEWS='http://127.0.0.1:1')
        self.process = subprocess.Popen([binary, '-data', data, '-listen', f'127.0.0.1:{port}'], env=env, stdout=self.log, stderr=subprocess.STDOUT)
        for _ in range(100):
            try:
                self.call('GET', '/api/hello')
                return
            except OSError:
                time.sleep(0.1)
        self.log.seek(0)
        raise SystemExit('does not start: ' + self.log.read()[-600:])

    def call(self, method, path, body=None):
        line = http.client.HTTPConnection('127.0.0.1', self.port, timeout=20)
        line.request(method, path, json.dumps(body) if body is not None else None, {'Cookie': 'porchlight=' + self.cookie} if self.cookie else {})
        answer = line.getresponse()
        text, cookie = answer.read().decode(), answer.getheader('Set-Cookie') or ''
        if 'porchlight=' in cookie:
            self.cookie = cookie.split('porchlight=')[1].split(';')[0]
        try:
            return answer.status, json.loads(text)
        except ValueError:
            return answer.status, text

    def stop(self):
        self.process.terminate()
        self.process.wait(20)


def seen(state):
    s = state['settings']
    things = [(t['id'], t['name'], t['kind'], t.get('address', ''), t.get('fix', '')) for t in state['things']]
    return things, s['alerts']['disk'], s['alerts']['after'], s['zone'], s['look'].get('theme')


def main(binary, tags):
    folder, bad = os.path.join(tempfile.gettempdir(), 'porchlight-old'), 0
    os.makedirs(folder, exist_ok=True)
    all_tags = subprocess.run(['git', '-C', ROOT, 'tag', '--sort=v:refname'], check=True, capture_output=True, text=True).stdout.split()
    for tag in tags or all_tags:
        old, data = build(tag, folder), tempfile.mkdtemp()
        try:
            a = One(old, data)
            a.call('POST', '/api/start', {'password': PASSWORD, 'zone': 'Asia/Manila'})
            for t in ({'kind': 'website', 'name': 'Wiki', 'address': 'http://127.0.0.1:1/wiki'}, {'kind': 'port', 'name': 'Door', 'address': '127.0.0.1:2'}, {'kind': 'script', 'name': 'nas'}):
                status, answer = a.call('POST', '/api/things', [t])
                assert status == 200, (tag, t, answer)
            ids = {t['name']: t['id'] for t in a.call('GET', '/api/state')[1]['things']}
            a.call('PATCH', '/api/things/' + ids['Wiki'], {'fix': 'Restart it.'})
            a.call('PATCH', '/api/settings', {'alerts': {'disk': 77}})
            # Before v1.21 such a limit was fine, and the new version has to start with it.
            a.call('PATCH', '/api/settings', {'alerts': {'memory': 1}})
            a.call('PATCH', '/api/things/' + ids['nas'], {'own': {'heat': 1}})
            time.sleep(1.5)
            before, cookie = seen(a.call('GET', '/api/state')[1]), a.cookie
            a.stop()

            b = One(binary, data)
            b.cookie = cookie
            status, state = b.call('GET', '/api/state')
            assert status == 200, (tag, 'the sign-in is lost', state)
            after = seen(state)
            assert state['settings']['alerts']['memory'] >= 10, (tag, 'a limit of 1%')
            assert all((t.get('own') or {}).get('heat') is None for t in state['things']), (tag, 'a limit of 1 degree')
            assert before == after, (tag, before, after)
            b.cookie = None
            assert b.call('POST', '/api/login', {'password': PASSWORD})[0] == 200, (tag, 'the password is lost')
            assert b.call('GET', '/api/things/' + ids['Wiki'])[0] == 200, tag
            b.stop()

            # An update that fails does this by itself, with its copy.
            first = os.path.join(data, 'history-v1.db')
            if os.path.exists(first):
                for end in ('-wal', '-shm'):
                    if os.path.exists(os.path.join(data, 'history.db' + end)):
                        os.remove(os.path.join(data, 'history.db' + end))
                os.replace(first, os.path.join(data, 'history.db'))
            c = One(old, data)
            assert c.call('POST', '/api/login', {'password': PASSWORD})[0] == 200, (tag, 'going back')
            assert seen(c.call('GET', '/api/state')[1])[0] == before[0], (tag, 'going back')
            c.stop()
            print('ok  ', tag, flush=True)
        except (AssertionError, SystemExit, KeyError) as e:
            bad += 1
            print('BAD ', tag, str(e)[:500], flush=True)
        finally:
            subprocess.run(['pkill', '-f', data])
            shutil.rmtree(data, ignore_errors=True)
    return bad


if __name__ == '__main__':
    sys.exit(main(os.path.abspath(sys.argv[1]), sys.argv[2:]))
