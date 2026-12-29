"""A pretend home for trying Porchlight: a Proxmox host, a NAS, websites, Telegram, and a
year of history. Nothing here needs the internet or a real server.

  python3 home.py ./porchlight        starts it on http://127.0.0.1:8060, password "blue mango tree 12 lamp"
"""
import http.client, http.server, json, math, os, random, shutil, sqlite3, ssl, subprocess, sys, tempfile, threading, time

PASSWORD = 'blue mango tree 12 lamp'
GB = 2**30


class Quiet(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a):
        pass

    def say(self, code, body, kind='text/html'):
        data = (body if isinstance(body, str) else json.dumps(body)).encode()
        self.send_response(code)
        self.send_header('Content-Type', kind if isinstance(body, str) else 'application/json')
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        self.wfile.write(data)


class Server(http.server.ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True
    request_queue_size = 128

    def handle_error(self, *a):
        pass


class Home:
    """off holds the names of what does not work now. Change it while Porchlight runs."""

    GUESTS = [  # id, kind, name, cpu, memory, disk, memory in GB, disk in GB
        ('node/pve', 'node', 'pve', 0.06, 0.58, 0.31, 16, 232),
        ('lxc/103', 'lxc', 'pihole', 0.01, 0.07, 0.28, 1, 4),
        ('lxc/104', 'lxc', 'media', 0.12, 0.44, 0.71, 4, 435),
        ('lxc/100', 'lxc', 'work', 0.09, 0.36, 0.19, 4, 40),
        ('lxc/101', 'lxc', 'apps', 0.02, 0.15, 0.12, 2, 20),
        ('qemu/201', 'qemu', 'windows', 0.05, 0.5, 0, 4, 64),
    ]
    SITES = [('Jellyfin', 8096, 'media'), ('Navidrome', 4533, 'media'), ('Immich', 2283, 'media'), ('Home Assistant', 8123, 'apps'), ('Paperless', 8010, 'apps'), ('My website', 8080, '')]
    DRIVES = [
        dict(id='d1', dev='sda', name='WD Red Plus 4 TB', kind='hdd', used=2700 * GB, total=3726 * GB, heat=37, main=False),
        dict(id='d2', dev='sdb', name='WD Red Plus 4 TB', kind='hdd', used=2650 * GB, total=3726 * GB, heat=38, main=False),
        dict(id='d3', dev='nvme0n1', name='Samsung 980 500GB', kind='nvme', used=88 * GB, total=465 * GB, heat=44, main=True),
    ]

    def __init__(self, binary, port=8060, base=0):
        self.binary, self.port, self.base = binary, port, base
        self.off, self.sent, self.health = set(), [], {}
        self.dir = tempfile.mkdtemp(prefix='porchlight-try-')
        self.cookie = self.key = self.process = None
        self.ids = {}
        self.stopped = False

    # The pretend world

    def world(self):
        home = self

        class Proxmox(Quiet):
            def do_GET(self):
                if 'pve' in home.off:
                    return self.connection.close()
                path = self.path.split('?')[0]
                if path.endswith('/cluster/resources'):
                    return self.say(200, {'data': home.resources()})
                if 'not-backed-up' in path:
                    return self.say(200, {'data': []})
                if '/rrddata' in path:
                    return self.say(200, {'data': []})
                if '/agent/' in path:
                    return self.say(500, {})
                self.say(200, {'data': []})

        class Telegram(Quiet):
            def do_POST(self):
                raw = self.rfile.read(int(self.headers.get('Content-Length') or 0))
                method = self.path.split('/')[-1]
                if 'telegram' in home.off:
                    return self.connection.close()
                result = {'message_id': len(home.sent) + 1}
                if method == 'getMe':
                    result = {'username': 'home_alerts_bot', 'id': 1}
                elif method == 'getUpdates':
                    code, home.code = getattr(home, 'code', None), None
                    result = [{'update_id': 1, 'message': {'text': code, 'chat': {'id': 7, 'first_name': 'Sam'}}}] if code else []
                    if not code:
                        time.sleep(1)
                elif raw[:1] == b'{':
                    home.sent.append((method, json.loads(raw)))
                self.say(200, {'ok': True, 'result': result})

        def site(name, on):
            class Site(Quiet):
                def do_GET(self):
                    if name in home.off or on in home.off:
                        return self.connection.close()
                    self.say(200, f'<title>{name}</title>hello')

            return Site

        cert = self.certificate()
        self.serve(Proxmox, 8006, cert)
        self.serve(Telegram, 7001)
        for name, port, on in self.SITES:
            self.serve(site(name, on), port)

    def serve(self, handler, port, cert=None):
        server = Server(('127.0.0.1', port + self.base), handler)
        if cert:
            context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
            context.load_cert_chain(*cert)
            server.socket = context.wrap_socket(server.socket, server_side=True, do_handshake_on_connect=False)
        threading.Thread(target=server.serve_forever, daemon=True).start()

    def certificate(self):
        crt, key = self.dir + '.crt', self.dir + '.key'
        subprocess.run(['openssl', 'req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:prime256v1', '-nodes', '-keyout', key, '-out', crt, '-days', '3', '-subj', '/CN=pve'], check=True, capture_output=True)
        return crt, key

    def resources(self):
        out = []
        for ref, kind, name, cpu, memory, disk, gb, disk_gb in self.GUESTS:
            off = name in self.off
            one = dict(id=ref, type=kind, node='pve', status='stopped' if off else 'online' if kind == 'node' else 'running')
            one.update(cpu=0 if off else cpu * random.uniform(0.7, 1.4), mem=0 if off else int(memory * gb * GB), maxmem=gb * GB, disk=int(disk * disk_gb * GB), maxdisk=disk_gb * GB, uptime=864000 + int(time.time()) % 10**6)
            if kind != 'node':
                one['name'] = name
            out.append(one)
        return out

    # Porchlight itself

    def start(self):
        env = dict(os.environ, PORCHLIGHT_TELEGRAM=f'http://127.0.0.1:{7001 + self.base}', PORCHLIGHT_REGISTRY='http://127.0.0.1:1', PORCHLIGHT_NEWS='http://127.0.0.1:1', PORCHLIGHT_DOMAINS='http://127.0.0.1:1')
        self.log = open(self.dir + '.log', 'a')
        self.process = subprocess.Popen([self.binary, '-data', self.dir, '-listen', f'127.0.0.1:{self.port}'], env=env, stdout=self.log, stderr=subprocess.STDOUT)
        for _ in range(100):
            try:
                return self.call('GET', '/api/hello')
            except OSError:
                time.sleep(0.1)
        raise SystemExit('Porchlight does not start: ' + open(self.dir + '.log').read()[-500:])

    def stop(self):
        self.process.terminate()
        return self.process.wait()

    def call(self, method, path, body=None, headers=None):
        line = http.client.HTTPConnection('127.0.0.1', self.port, timeout=60)
        headers = dict(headers or {})
        if self.cookie:
            headers.setdefault('Cookie', 'porchlight=' + self.cookie)
        line.request(method, path, None if body is None else body if isinstance(body, (str, bytes)) else json.dumps(body), headers)
        answer = line.getresponse()
        text = answer.read().decode('utf8', 'replace')
        cookie = answer.getheader('Set-Cookie') or ''
        if 'porchlight=' in cookie:
            self.cookie = cookie.split('porchlight=')[1].split(';')[0]
        try:
            return answer.status, json.loads(text)
        except ValueError:
            return answer.status, text

    def ok(self, *args):
        status, data = self.call(*args)
        assert status == 200, (args, status, data)
        return data

    def furnish(self, history=True):
        """Adds everything, the way a person would."""
        self.ok('POST', '/api/start', {'password': PASSWORD, 'zone': 'Asia/Manila'})
        self.ok('POST', '/api/proxmox', {'address': f'127.0.0.1:{8006 + self.base}', 'user': 'porchlight@pve!look', 'secret': 'good'})
        self.ok('POST', '/api/things', [dict(kind='proxmox', name=g[2], address=g[0], runsOn='' if g[1] == 'node' else 'node/pve') for g in self.GUESTS])
        self.names()
        self.ok('POST', '/api/things', [dict(kind='script', name='nas', about='Photos and backups')])
        self.names()
        self.ok('POST', '/api/things', [dict(kind='website', name=n, address=f'http://127.0.0.1:{p + self.base}', runsOn=self.ids.get(on, '')) for n, p, on in self.SITES])
        self.names()
        self.key = self.ok('POST', f"/api/things/{self.ids['nas']}/script", {})['key']
        self.code = self.ok('POST', '/api/telegram/code', {})['code']
        self.ok('POST', '/api/telegram', {'token': '123456:abcdefghijklmnopqrstuvwxyz'})
        self.ok('PATCH', '/api/things/' + self.ids['media'], {'about': 'Movies, music and photos', 'fix': 'Restart media in Proxmox.'})
        self.report()
        threading.Thread(target=self.reports, daemon=True).start()
        if history:
            self.stop()
            self.remember()
            self.start()
            self.report()

    def names(self):
        self.ids = {t['name']: t['id'] for t in self.ok('GET', '/api/state')['things']}

    def reports(self):
        while not self.stopped:
            time.sleep(20)
            try:
                self.report()
            except OSError:
                pass

    def report(self):
        if 'nas' in self.off or not self.key:
            return
        r = random.uniform(0.8, 1.2)
        body = dict(script=3, cpu=7 * r, memory=61, memUsed=5 * GB, memTotal=8 * GB, disk=19, diskUsed=88 * GB, diskTotal=465 * GB, heat=46 * r, uptime=4000000, drives=self.DRIVES)
        _, answer = self.call('POST', '/api/report', body, {'Authorization': 'Bearer ' + self.key, 'Cookie': ''})
        if isinstance(answer, dict) and answer.get('health'):
            for d in self.DRIVES:
                self.call('POST', '/api/health', self.smart(d), {'Authorization': 'Bearer ' + self.key, 'X-Drive': d['id'], 'Cookie': ''})

    def smart(self, drive):
        bad = self.health.get(drive['id'], 0)
        if drive['kind'] == 'nvme':
            return json.dumps({'smart_status': {'passed': True}, 'nvme_smart_health_information_log': {'critical_warning': 0, 'percentage_used': 6, 'media_errors': bad, 'unsafe_shutdowns': 12}, 'power_on_time': {'hours': 9100}})
        return json.dumps({'smart_status': {'passed': bad < 100}, 'ata_smart_attributes': {'table': [{'id': 5, 'raw': {'value': bad}}, {'id': 197, 'raw': {'value': bad}}]}, 'power_on_time': {'hours': 21000}})

    def remember(self):
        """Writes a year of history, with a few times when something was down."""
        path = os.path.join(self.dir, 'settings.json')
        settings = json.load(open(path))
        now = int(time.time())
        for t in settings['things']:
            t['added'] = now - 365 * 86400
        json.dump(settings, open(path, 'w'))
        shutil.copy(path, path + '.spare')
        rnd = random.Random(4)
        db = sqlite3.connect(os.path.join(self.dir, 'history.db'))
        db.execute('DELETE FROM history')
        db.execute('DELETE FROM outage')
        servers = {g[2]: g[3:6] for g in self.GUESTS}
        servers['nas'] = (0.07, 0.61, 0.19)
        broke = now - 3 * 3600 - 900
        fixed = broke + 720
        # A thing has a short number, and a value is a whole number.
        numbers, rows = {}, []

        def number(thing):
            if thing not in numbers:
                db.execute('INSERT OR IGNORE INTO name (thing) VALUES (?)', (thing,))
                numbers[thing] = db.execute('SELECT id FROM name WHERE thing = ?', (thing,)).fetchone()[0]
            return numbers[thing]

        def row(step, thing, t, *values):
            rows.append((step, number(thing), t, *(None if v is None else round(v * many) for v, many in zip(values, (10, 10, 10, 100, 10)))))

        spans = ((0, 1, 30), (300, 9, 300), (3600, 35, 3600), (86400, 365, 86400))
        for name, id in self.ids.items():
            for step, days, every in spans:
                for t in range((now - days * 86400) // every * every, now, every):
                    if broke <= t < fixed and name in ('media', 'Jellyfin', 'Navidrome', 'Immich'):
                        continue
                    wave = math.sin(t / 13750) + 0.4 * math.sin(t / 2100 + len(name)) + rnd.gauss(0, 0.3)
                    if name in servers:
                        cpu, memory, disk = servers[name]
                        row(step, id, t, None, max(0.3, 100 * cpu * (1 + 0.4 * wave)), min(99, 100 * memory * (1 + 0.04 * wave)), None if not disk else 100 * disk - 4 * (now - t) / 86400 / 365, 45 + 3 * wave if name in ('pve', 'nas') else None)
                    else:
                        row(step, id, t, max(1, (38 if name == 'Internet' else 9 + len(name)) * (1 + 0.15 * wave)), None, None, None, None)
        for d in self.DRIVES:
            for step, days, every in spans[1:]:
                for t in range((now - days * 86400) // every * every, now, every):
                    row(step, f"{self.ids['nas']}:{d['id']}", t, None, None, None, 100 * d['used'] / d['total'] - 6 * (now - t) / 86400 / 365, d['heat'] + 2 * math.sin(t / 13750))
        db.executemany('INSERT OR REPLACE INTO history VALUES (?,?,?,?,?,?,?,?)', rows)
        for name in (x for x in ('media', 'Jellyfin', 'Navidrome', 'Immich') if x in self.ids):
            db.execute('INSERT INTO outage (thing, start, end) VALUES (?,?,?)', (self.ids[name], broke, fixed))
        for days, seconds in ((9, 600), (17, 1200), (24, 660), (80, 7200)):
            db.execute('INSERT INTO outage (thing, start, end) VALUES (?,?,?)', (self.ids['Internet'], now - days * 86400, now - days * 86400 + seconds))
        db.commit()
        db.close()

    def close(self):
        self.stopped = True
        if self.process and self.process.poll() is None:
            self.stop()
        shutil.rmtree(self.dir, ignore_errors=True)
        for end in ('.crt', '.key', '.log'):
            if os.path.exists(self.dir + end):
                os.remove(self.dir + end)


if __name__ == '__main__':
    home = Home(sys.argv[1])
    try:
        home.world()
        home.start()
        home.furnish()
        print(f'http://127.0.0.1:{home.port}  password: {PASSWORD}')
        print('Type a name to turn it off or on, like media or Jellyfin. Ctrl-C ends it.')
        for line in sys.stdin:
            home.off ^= {line.strip()}
            print('off now:', ', '.join(sorted(home.off)) or 'nothing')
        while True:
            time.sleep(60)
    except KeyboardInterrupt:
        pass
    finally:
        home.close()
