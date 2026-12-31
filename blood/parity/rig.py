"""Runs the same steps with both programs and compares output, exit status, requests and files."""

import base64
import calendar
import difflib
import fcntl
import json
import os
import pty
import re
import select
import shutil
import signal
import socket
import struct
import subprocess
import sys
import tempfile
import termios
import time

from fake import Fake

BINS = {'go': '/bin-go/check-usage', 'blood': '/bin-blood/check-usage'}
H = '/h/u'
GROUP = os.path.basename(sys.argv[0]).removesuffix('.py')
KNOWN = {}
with open('/parity/known-differences.txt') as f:
    for line in f:
        if line.count(' | ') == 2:
            name, count, _ = line.split(' | ')
            KNOWN[name] = count
os.makedirs('/b', exist_ok=True)
# The only system programs the two can find.
for tool in 'sh cat echo basename touch rm sed head sleep date id mkdir cp ln curl env true'.split():
    if not os.path.exists('/b/' + tool):
        os.symlink('/usr/bin/' + tool, '/b/' + tool)


def jwt(**k):
    e = lambda o: base64.urlsafe_b64encode(json.dumps(o).encode()).decode().rstrip('=')
    return f'{e({"alg": "none"})}.{e(k)}.sig'


# Times a case itself supplies. They are the same for both programs, so they are compared as they are.
FIXED = set()


def times(value):
    text = repr(value)
    dates = re.findall(r'\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ', text)
    return {int(found[:10]) for found in re.findall(r'(?<!\d)\d{10}(?:\d{3})?(?!\d)', text)} | {
        calendar.timegm(time.strptime(date, '%Y-%m-%dT%H:%M:%SZ')) for date in dates if date > '2020'
    }


def norm(t, now):
    """Replaces what differs on every run: random IDs, and times close to a duration the programs use."""
    t = t.replace('\r\n', '\n').replace('\x1b]11;?\x1b\\\x1b[6n', '')
    t = (
        re.sub(r'\x1b\[47;30m.*|^ *[█▀▄][█▀▄ ]*$', '<QR>', t, flags=re.M)
        .replace('/bin-go/', '/BIN/')
        .replace('/bin-blood/', '/BIN/')
    )
    t = re.sub(r'(decode [\w /.-]*?response: )[^\n]*?(?="?$)', r'\1...', t, flags=re.M)
    t = re.sub(r'(parse [\w -]*? time: )[^\n]*?(?="?$)', r'\1...', t, flags=re.M)

    def near(m):
        v = int(m[0])
        s = v / 1000 if v > 1e11 else v
        if int(s) in FIXED:
            return m[0]
        d = s - now
        for lab, off in (
            ('NOW', 0),
            ('+30', 30),
            ('+60', 60),
            ('+300', 300),
            ('+600', 600),
            ('+180', 180),
            ('+360', 360),
            ('+540', 540),
            ('+700', 700),
            ('+15m', 900),
            ('+20m', 1200),
            ('+1h', 3600),
            ('+8h', 28800),
            ('+90d', 7776000),
        ):
            if abs(d - off) <= (12 if off < 120 else 28):
                return f'<{lab}{"ms" if v > 1e11 else ""}>'
        return m[0]

    t = re.sub(r'\b\d{10}(?:\d{3})?\b', near, t)
    # Go checks required fields in random order, so which missing one it names changes.
    t = re.sub(r'"data": "\w+ is required"', '"data": "<field> is required"', t)
    t = re.sub(r'\b[0-9a-f]{64}\b', '<HASH>', t)
    t = re.sub(r'\b[0-9a-f]{32}\b', '<ID32>', t)
    t = re.sub(r'\b[0-9a-f]{24}\b', '<ID24>', t)
    t = re.sub(r'\b[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}\b', '<UUID>', t)
    t = re.sub(r'(?<![\w-])[A-Za-z0-9_-]{86}(?![\w-])', '<TOK86>', t)
    t = re.sub(r'(?<![\w-])[A-Za-z0-9_-]{43}(?![\w-])', '<TOK43>', t)
    t = re.sub(r'(?<![\w-])[A-Za-z0-9_-]{32}(?![\w-])', '<TOK32>', t)
    t = re.sub(time.strftime('%Y-%m-%d ', time.localtime(now)) + r'\d\d:\d\d', '<TODAY>', t)
    return t


def num(v):
    if isinstance(v, dict):
        return {k: num(x) for k, x in v.items()}
    if isinstance(v, list):
        return [num(x) for x in v]
    return int(v) if isinstance(v, float) and v == int(v) else v


def slim(v):
    if isinstance(v, dict):
        return {k: slim(x) for k, x in v.items() if x not in (None, '', 0, False) and x != []}
    if isinstance(v, list):
        return [slim(x) for x in v]
    return v


def canon(t, thin=False):
    try:
        v = num(json.loads(t))
        return json.dumps(slim(v) if thin else v, indent=1, sort_keys=True, ensure_ascii=False)
    except Exception:
        return t


def tree(now):
    out = {}
    for d, _, fs in os.walk('/h'):
        for f in fs:
            p = os.path.join(d, f)
            rel = p[3:]
            if rel.endswith('.lock') or '/.blood' in rel:
                continue
            if '/accounts/' in rel:
                try:
                    rel = 'cache of ' + base64.urlsafe_b64decode(f[:-5] + '==').decode()
                except ValueError:
                    pass
            key = rel if rel.startswith('cache') else norm(rel, now)
            if os.path.islink(p):
                out.setdefault(key, []).append('link ' + os.readlink(p))
                continue
            raw = open(p, 'rb').read()
            body = canon(raw.decode('utf8', 'replace'), True) if len(raw) < 300000 else f'<{len(raw)} bytes>'
            # systemd reads a service file either way: Go makes it 0644, Blood 0600.
            out.setdefault(key, []).append(
                f'mode {0o644 if p.endswith(".service") else os.stat(p).st_mode & 0o777:o}\n' + norm(body, now)
            )
    # Random file names look alike here, so files that share a label are compared as one sorted list.
    return {key: '\n'.join(sorted(parts)) for key, parts in out.items()}


class Run:
    def __init__(self, which, fake, env):
        self.b, self.fake, self.env, self.now, self.out = BINS[which], fake, env, time.time(), []
        self.which = which
        self.procs = []
        self.vars = {}

    def note(self, label, text):
        self.out.append(f'## {label}\n' + norm(text, self.now))

    def sub(self, a):
        return [self.fmt(x) for x in a]

    def fmt(self, x):
        for k, v in self.vars.items():
            x = x.replace('{' + k + '}', v)
        return x

    def cmd(self, args, stdin='', show=True, js=False, env={}, timeout=40):
        r = subprocess.run(
            [self.b] + self.sub(args),
            input=self.fmt(stdin).encode(),
            capture_output=True,
            env={**self.env, **env},
            cwd=H,
            timeout=timeout,
        )
        o, e = r.stdout.decode('utf8', 'replace'), r.stderr.decode('utf8', 'replace')
        if show:
            self.note('$ ' + ' '.join(args), f'exit {r.returncode}\n--out\n{canon(o) if js else o}\n--err\n{e}')
        return o

    def tty(self, args, talk, env={}, timeout=30, size=(40, 120)):
        """talk: list of (text to wait for, what to type)."""
        pid, fd = pty.fork()
        if pid == 0:
            os.chdir(H)
            os.execve(self.b, [self.b] + self.sub(args), {**self.env, 'TERM': 'xterm-256color', **env})
        fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', *size, 0, 0))
        buf, seen, talk, end, st = b'', 0, list(talk), time.time() + timeout, None
        while time.time() < end:
            if talk:
                at = buf.find(talk[0][0].encode(), seen)
                if at >= 0:
                    seen = at + len(talk[0][0].encode())
                    t = talk.pop(0)[1]
                    time.sleep(0.05)
                    os.write(
                        fd, (self.fmt(t) if isinstance(t, str) else t(self, buf.decode('utf8', 'replace'))).encode()
                    )
                    continue
            r, _, _ = select.select([fd], [], [], 0.2)
            if r:
                try:
                    d = os.read(fd, 65536)
                except OSError:
                    d = b''
                if not d:
                    break
                buf += d
        else:
            os.kill(pid, 9)
            buf += b'\n<<TIMED OUT waiting for ' + repr(talk[:1]).encode() + b'>>'
        _, st = os.waitpid(pid, 0)
        os.close(fd)
        t = buf.decode('utf8', 'replace')
        self.note('tty$ ' + ' '.join(args), f'exit {os.waitstatus_to_exitcode(st)}\n{t}')
        return t

    def serve(self, args=('server', 'serve'), env={}, port=8787):
        f = tempfile.TemporaryFile()
        p = subprocess.Popen([self.b] + list(args), stdout=f, stderr=subprocess.STDOUT, env={**self.env, **env}, cwd=H)
        self.procs.append((p, f))
        for _ in range(100):
            try:
                socket.create_connection(('127.0.0.1', port), 1).close()
                break
            except OSError:
                time.sleep(0.05)
        time.sleep(0.6)
        return p

    def stop(self):
        for p, f in self.procs:
            if p.poll() is None:
                p.send_signal(signal.SIGTERM)
            try:
                p.wait(15)
            except subprocess.TimeoutExpired:
                p.kill()
            f.seek(0)
            self.note('server log', f'exit {p.returncode}\n' + '\n'.join(sorted(f.read().decode().splitlines())))
        self.procs = []

    def http(self, method, path, body=None, headers={}, port=8787, show=True, label=None):
        import http.client

        c = http.client.HTTPConnection('127.0.0.1', port, timeout=20)
        h = {k: self.fmt(v) for k, v in headers.items()}
        b = self.fmt(body).encode() if isinstance(body, str) else body
        c.request(method, path, b, h)
        r = c.getresponse()
        raw = r.read().decode('utf8', 'replace')
        hs = {
            k.lower(): v
            for k, v in r.getheaders()
            if k.lower() not in ('date', 'content-length', 'connection', 'transfer-encoding', 'keep-alive')
        }
        if show:
            self.note(
                label or f'{method} {path}', f'{r.status}\n{json.dumps(hs, sort_keys=True, indent=1)}\n{canon(raw)}'
            )
        return r.status, raw


def compare(name, fake, fn, files={}, env={}, routes={}, keep=lambda k: True, sort_req=True, ignore=''):
    got = {}
    for which in ('go', 'blood'):
        shutil.rmtree('/h', ignore_errors=True)
        os.makedirs(H)
        for p, c in files.items():
            c = c() if callable(c) else c
            full = os.path.join(H, p)
            os.makedirs(os.path.dirname(full), exist_ok=True)
            m = 0o600
            if isinstance(c, tuple):
                c, m = c
            open(full, 'w').write(c if isinstance(c, str) else json.dumps(c))
            os.chmod(full, m)
        e = {'HOME': H, 'PATH': f'{H}/bin:/b', 'LANG': 'C.UTF-8', 'TZ': 'Europe/Amsterdam', 'USER': 'tester', **env}
        replies = routes() if callable(routes) else routes
        fake.set(replies)
        FIXED.clear()
        FIXED.update(times(replies), times({p: c() if callable(c) else c for p, c in files.items()}))
        r = Run(which, fake, e)
        try:
            fn(r)
        except Exception as x:
            r.note('RIG ERROR', repr(x))
        r.stop()
        for q in fake.log:
            if q['h'].get('user-agent') == 'Go-http-client/1.1':
                q['h']['user-agent'] = 'check-usage/1.0.0'
            if q['h'].get('accept') == '*/*':
                del q['h']['accept']
            try:
                q['b'] = json.dumps(json.loads(q['b']), sort_keys=True)
            except ValueError:
                pass
        if ignore:
            fake.log = [q for q in fake.log if ignore not in q['u']]
        reqs = [norm(json.dumps(q, sort_keys=True), r.now) for q in fake.log]
        if sort_req:
            reqs.sort()
        got[which] = {
            **{f'step {i:03} {text.splitlines()[0][3:]}': text for i, text in enumerate(r.out)},
            'requests': '\n'.join(reqs),
            **{'file ' + k: v for k, v in tree(r.now).items() if keep(k)},
        }
    changed = 0
    for k in sorted(set(got['go']) | set(got['blood'])):
        a, b = got['go'].get(k, '<missing>'), got['blood'].get(k, '<missing>')
        if a != b:
            if not changed:
                print(f'\n===== {name}')
            lines = list(difflib.unified_diff(a.splitlines(), b.splitlines(), 'go', 'blood', lineterm='', n=1))[2:]
            changed += sum(line[0] in '+-' for line in lines)
            print('\n'.join([f'--- {k}', *(line[:400] for line in lines[:80])]))
    os.makedirs(f'/results/{GROUP}', exist_ok=True)
    with open(f'/results/{GROUP}/{name.replace("/", "_").replace(" ", "_")}.json', 'w') as f:
        json.dump(got, f, indent=1, ensure_ascii=False)
    broken = any('RIG ERROR' in v or 'TIMED OUT' in v for g in got.values() for v in g.values())
    report(name, changed, broken)


def report(name, changed, broken=False):
    """Prints one result. A case in known-differences.txt has to differ by exactly as much as it says there."""
    expected = KNOWN.get(f'{GROUP}: {name}', '0')
    fine = changed > 0 if expected == 'some' else changed == int(expected)
    result = 'BROKEN' if broken else 'DIFFER' if not fine else 'known' if changed else 'same'
    print(
        f'{result:<7}{name}' + (f' ({changed} differences, expected {expected})' if result == 'DIFFER' else ''),
        flush=True,
    )


ONLY = sys.argv[1] if len(sys.argv) > 1 else ''
FAKE = None


def case(name, fn, **options):
    global FAKE
    if ONLY not in name:
        return
    FAKE = FAKE or Fake()
    compare(name, FAKE, fn, **options)
