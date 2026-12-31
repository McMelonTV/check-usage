import threading, tarfile, io, hashlib
from rig import *
from samples import *

D = 'POST auth.openai.com/api/accounts/deviceauth/'
TK = 'POST auth.openai.com/oauth/token'
CK = 'POST platform.claude.com/v1/oauth/token'
CP = 'POST api2.cursor.sh/auth/poll'
ME = 'POST api2.cursor.sh/aiserver.v1.DashboardService/GetMe'


def dev(**o):
    return good(
        **{
            D + 'usercode': (200, dict(device_auth_id='dev-1', user_code='ABCD-1234', interval='1')),
            D + 'token': [(403, ''), (404, ''), (200, dict(authorization_code='code-1', code_verifier='ver-1'))],
            CP: [(404, ''), (200, dict(accessToken=jwt(exp=NOW + 90000)))],
            **o,
        }
    )


idt = lambda plan='pro', email='me@example.com', acct='acct-1': (
    200,
    dict(
        id_token=jwt(
            email=email, **{'https://api.openai.com/auth': dict(chatgpt_plan_type=plan, chatgpt_account_id=acct)}
        ),
        access_token=jwt(exp=NOW + 90000, n=2),
        refresh_token='rt-new',
    ),
)
L = ['server', 'accounts', 'login', '--provider']
RA = ['server', 'accounts', 'reauth']


def both(args, talk=None, **k):
    return lambda r: (r.tty(args, talk) if talk else r.cmd(args, **k), r.cmd(['server', 'accounts', 'list']))


B = dict(routes=dev)
case('codex new', both(L + ['codex']), **B)
case('codex named', both(L + ['codex', '--name', ' Mine ']), **B)
case('codex existing', both(L + ['codex']), files=accounts(CODEX), **B)
case('codex existing same plan', both(L + ['codex']), files=accounts({**CODEX, 'plan_type': 'PRO'}), **B)
case('codex other name', both(L + ['codex', '--name', 'Other']), files=accounts(CODEX), **B)
case(
    'codex real plan change',
    both(L + ['codex']),
    files=accounts(CODEX),
    routes=lambda: dev(
        **{'GET chatgpt.com/backend-api/wham/usage': [(200, dict(plan_type='plus')), (200, dict(plan_type='team'))]}
    ),
)
case(
    'codex no identity',
    both(L + ['codex']),
    routes=lambda: dev(**{TK: (200, dict(id_token='x', access_token='a', refresh_token='r'))}),
)
for i, e in enumerate(
    [(500, 'boom'), (200, {}), (200, dict(device_auth_id='a', user_code='b', interval='')), (400, 'x')]
):
    case(
        f'codex start fails {i}',
        both(L + ['codex']),
        routes=lambda: dev(**{D + 'usercode': e, D + 'token': (400, dict(error='denied'))}),
    )
for i, e in enumerate([(400, 'bad'), (200, {}), (200, dict(authorization_code='a'))]):
    case(f'codex poll fails {i}', both(L + ['codex']), routes=lambda: dev(**{D + 'token': e}))
for i, e in enumerate([(400, 'bad'), (200, dict(access_token='x'))]):
    case(f'codex exchange fails {i}', both(L + ['codex']), routes=lambda: dev(**{TK: e}))
case('codex reauth', both(RA + ['Work Codex']), files=accounts(CODEX), **B)
case(
    'codex reauth other person',
    both(RA + ['Work Codex']),
    files=accounts(CODEX),
    routes=lambda: dev(**{TK: idt(email='you@example.com')}),
)
case(
    'codex reauth other id',
    both(RA + ['Work Codex']),
    files=accounts(CODEX),
    routes=lambda: dev(**{TK: idt(acct='acct-2')}),
)
case(
    'codex reauth no email', both(RA + ['Work Codex']), files=accounts(CODEX), routes=lambda: dev(**{TK: idt(email='')})
)


def browser(visits, args=L + ['codex', '--auth-flow', 'browser']):
    def go(r):

        def click():
            for _ in range(100):
                time.sleep(0.1)
                try:
                    socket.create_connection(('127.0.0.1', 1455), 1).close()
                    break
                except OSError:
                    pass
            for v in visits:
                time.sleep(0.3)
                t = open('/tmp/out').read()
                st = re.search(r'&state=([\w-]+)', t)
                url = v.replace('{state}', st[1] if st else 'none')
                try:
                    r.http('GET', url, None, {}, port=1455, label='visit ' + v)
                except OSError:
                    r.note('visit ' + v, 'refused')

        t = threading.Thread(target=click)
        t.start()
        with open('/tmp/out', 'w') as o:
            p = subprocess.run(
                [r.b] + args, stdout=o, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL, env=r.env, cwd=H, timeout=40
            )
        t.join()
        r.note(
            'browser login',
            f'exit {p.returncode}\n' + re.sub(r'(challenge=|state=)[\w-]+', r'\1X', open('/tmp/out').read()),
        )

    return go


case('browser ok', browser(['/favicon.ico', '/auth/callback?code=c1&state={state}']), **B)
case('browser wrong state', browser(['/auth/callback?code=c1&state=zzz']), **B)
case('browser no state', browser(['/auth/callback?code=c1']), **B)
case('browser error', browser(['/auth/callback?error=access_denied&error_description=You+said+no&state={state}']), **B)
case('browser no code', browser(['/auth/callback?state={state}']), **B)
case('browser cancel', browser(['/cancel']), **B)
case(
    'browser exchange fails', browser(['/auth/callback?code=c1&state={state}']), routes=lambda: dev(**{TK: (400, 'no')})
)
case(
    'browser reauth',
    browser(['/auth/callback?code=c1&state={state}'], RA + ['--auth-flow', 'oauth', 'Work Codex']),
    files=accounts(CODEX),
    **B,
)
for i, c in enumerate(['abc\n', ' abc#{state} \n', 'abc#wrong\n', '#x\n', '', '\n']):
    case(
        f'claude code {i}',
        both(
            L + ['claude'],
            [('signing in: ', (lambda r, t, c=c: c.replace('{state}', re.search(r'&state=([\w-]+)', t)[1])))]
            if '{' in c
            else None,
            stdin=c,
        ),
        **B,
    )
case('claude existing', both(L + ['claude'], stdin='abc\n'), files=accounts(CLAUDE), **B)
case('claude reauth', both(RA + ['claude'], stdin='abc\n'), files=accounts(CLAUDE), **B)
case('claude exchange fails', both(L + ['claude'], stdin='abc\n'), routes=lambda: dev(**{CK: (400, dict(error='bad'))}))
case(
    'claude no refresh', both(L + ['claude'], stdin='abc\n'), routes=lambda: dev(**{CK: (200, dict(access_token='a'))})
)
case(
    'claude no profile',
    both(L + ['claude'], stdin='abc\n'),
    routes=lambda: dev(**{'GET api.anthropic.com/api/oauth/profile': (500, '')}),
)
case('cursor new', both(L + ['cursor']), **B)
case('cursor existing', both(L + ['cursor']), files=accounts(CURSOR), **B)
case('cursor other name', both(L + ['cursor', '--name', 'Two']), files=accounts(CURSOR), **B)
case('cursor reauth', both(RA + ['cursor']), files=accounts(CURSOR), **B)
case(
    'cursor other person',
    both(RA + ['cursor']),
    files=accounts(CURSOR),
    routes=lambda: dev(**{ME: (200, dict(workosId='wos-9', email='x@y.z'))}),
)
case('cursor no id', both(L + ['cursor']), routes=lambda: dev(**{ME: (200, {})}))
case(
    'cursor no key',
    both(L + ['cursor']),
    routes=lambda: dev(**{'POST api2.cursor.sh/aiserver.v1.DashboardService/CreateUserApiKey': (200, {})}),
)
case('cursor poll fails', both(L + ['cursor']), routes=lambda: dev(**{CP: (500, 'secret')}))


def rpcflow(r):
    r.cmd(['server', 'init'], show=False)
    p = subprocess.Popen(
        [r.b, 'server', 'api', 'serve'],
        stdin=subprocess.PIPE,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        env=r.env,
        cwd=H,
        text=True,
    )
    n = 0

    def q(m, a):
        nonlocal n
        n += 1
        p.stdin.write(json.dumps(dict(jsonrpc='2.0', id=n, method=m, params=a)) + '\n')
        p.stdin.flush()
        l = p.stdout.readline()
        r.note(m, canon(l))
        return json.loads(l).get('result') or {}

    s = q('auth.device.begin', {'provider': 'codex'})
    [
        q('auth.device.poll', {'provider': 'codex', 'session_id': s['session_id'], 'user_code': s['user_code']})
        for _ in range(3)
    ]
    s = q('auth.oauth.begin', {'provider': 'claude'})
    q('auth.oauth.complete', {'provider': 'claude', 'session_id': s['session_id'], 'code': 'abc'})
    q('auth.oauth.complete', {'provider': 'claude', 'session_id': s['session_id'], 'code': 'abc', 'name': 'C2'})
    s = q('auth.browser.begin', {'provider': 'cursor'})
    [q('auth.browser.poll', {'provider': 'cursor', 'session_id': s['session_id']}) for _ in range(3)]
    s = q('auth.browser.begin', {'provider': 'cursor'})
    q('auth.browser.poll', {'provider': 'cursor', 'session_id': s['session_id'], 'account': 'Work Codex'})
    s = q('auth.browser.begin', {'provider': 'cursor'})
    q('auth.browser.poll', {'provider': 'cursor', 'session_id': s['session_id'], 'account': 'me', 'name': 'Renamed'})
    q('accounts.list', {})
    p.stdin.close()
    p.wait(10)


case('rpc sign-ins', rpcflow, files=accounts(CODEX), **B)


# native command-line tools
def sh(body):
    return ('#!/bin/sh\n' + body, 0o755)


CX = """#!/py/bin/python3 -I
import sys, json, os
R = json.loads(os.environ.get('CXR', '{}'))
for l in sys.stdin:
    m = json.loads(l); open('/h/u/cx.log', 'a').write(json.dumps([m, os.environ.get('CODEX_HOME'), sys.argv[1:]]) + '\\n')
    if 'id' not in m: print('{"method":"note","params":{}}', flush=True); continue
    print(json.dumps({'id': m['id'], **R.get(m['method'], {'result': {}})}), flush=True)
"""
W = lambda u, m, r=NOW + 7230: dict(usedPercent=u, windowDurationMins=m, resetsAt=r)
AC = {
    'account/read': {
        'result': {'account': {'type': 'chatgpt', 'email': 'me@example.com', 'planType': 'plus'}, 'userId': 'u1'}
    }
}
lim = lambda **k: json.dumps({**AC, 'account/rateLimits/read': {'result': k}})
N = lambda drv, prov, **k: dict(
    id='9' * 24, name='Nat', provider=prov, auth_data=dict(type='native_cli', native_cli=dict(driver=drv, **k))
)


def nat(r):
    r.cmd(['server', 'api', 'usage.get', '{}'], js=True)
    r.cmd(['server', 'api', 'usage.get', '{"refresh":false}'], js=True)
    r.cmd(['server', 'api', 'resets.get', '{"account":"Nat","refresh":false}'], js=True)


CASES = [
    lim(rateLimits=dict(planType='pro', primary=W(10, 300), secondary=W(20.5, 10080))),
    lim(
        rateLimits=dict(planType='pro'),
        rateLimitsByLimitId=dict(
            codex=dict(primary=W(1, 300), secondary=None),
            spark=dict(limitName='Spark', primary=W(5, 300), secondary=W(6, 43200)),
            abc=dict(primary=W(7, None)),
        ),
        rateLimitResetCredits=dict(
            availableCount=1,
            credits=[
                dict(status='available', title='T', grantedAt=NOW - 5000, expiresAt=NOW + 90030),
                dict(status='redeemed', title=None, grantedAt=1, expiresAt=None),
            ],
        ),
    ),
    lim(rateLimits=dict(primary=W(120, 300))),
    lim(rateLimits={}),
    json.dumps({'account/read': {'result': {'account': None}}}),
    json.dumps({'account/read': {'result': {'account': {'type': 'apiKey'}}}}),
    json.dumps({'initialize': {'error': {'message': 'x'}}}),
    json.dumps({**AC, 'account/rateLimits/read': {'error': {'m': 1}}}),
    json.dumps({'initialize': {'method': 'ask', 'params': {}}}),
]
for i, c in enumerate(CASES):
    case(
        f'native codex {i}',
        nat,
        files={**accounts(N('codex', 'codex', env={'CODEX_HOME': '/x'})), 'bin/codex': (CX, 0o755)},
        env={'CXR': c},
    )
case('native codex missing', nat, files=accounts(N('codex', 'codex')))
case('native codex dies', nat, files={**accounts(N('codex', 'codex')), 'bin/codex': sh('exit 3')})
case(
    'native codex silent', nat, files={**accounts(N('codex', 'codex', timeout_seconds=2)), 'bin/codex': sh('sleep 60')}
)
case('native codex noise', nat, files={**accounts(N('codex', 'codex')), 'bin/codex': sh('echo hello; sleep 5')})
case(
    'native other person',
    nat,
    files={**accounts({**N('codex', 'codex'), 'email': 'you@example.com'}), 'bin/codex': (CX, 0o755)},
    env={'CXR': CASES[0]},
)
FB = {**CODEX, 'name': 'Nat', 'auth_data': {**CODEX['auth_data'], 'native_cli': dict(driver='codex', fallback=True)}}
case('fallback', nat, files=accounts(FB), routes=good)
case('fallback fails', nat, files=accounts(FB), routes={})
case(
    'fallback off',
    nat,
    files=accounts({**FB, 'auth_data': {**FB['auth_data'], 'native_cli': dict(driver='codex')}}),
    routes=good,
)
bk = lambda **k: dict(bucketId='gemini-weekly', window='weekly', resetTime=iso(90030), **k)
AG = [
    dict(
        status='SUCCESS',
        command=dict(
            name='usage',
            data=dict(
                groups=[
                    dict(
                        displayName='Gemini Models',
                        buckets=[
                            bk(remainingFraction=0.25),
                            dict(id='x', displayName='Five hour limit', remaining_fraction=1, reset_time=iso(3630)),
                            dict(name='zzz'),
                        ],
                    ),
                    dict(
                        display_name='Claude and GPT models',
                        buckets=[
                            dict(bucket_id='5h', remaining=dict(case='remaining_fraction', value=0.5)),
                            dict(window='7d', disabled=True),
                            dict(window='7d'),
                        ],
                    ),
                    dict(name='', buckets=[bk()]),
                ]
            ),
        ),
    ),
    dict(status='SUCCESS', command=dict(name='usage', data=dict(response=dict(summary=dict(groups=[]))))),
    dict(status='ERROR'),
    5,
]
for i, a in enumerate(AG):
    case(
        f'native agy {i}',
        nat,
        files={
            **accounts(N('agy', 'antigravity')),
            'agy.json': a if isinstance(a, dict) else '5',
            'bin/agy': sh(
                '[ "$1" = -p ] || exit 1\necho "$*|$PWD|$BROWSER|$AGY_CLI_DISABLE_AUTO_UPDATE" | sed "s/probe-[A-Za-z0-9]*/probe-X/g" >> /h/u/agy.log; xdg-open x; echo $? >> /h/u/agy.log; cat /h/u/agy.json'
            ),
        },
    )
AP = """#!/py/bin/python3 -I
import sys, os, json, ssl, http.server
if len(sys.argv) > 1: print(open('/h/u/agy.json').read()); sys.exit()
class H(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_POST(self):
        b = self.rfile.read(int(self.headers['Content-Length'])).decode(); ok = self.headers.get('X-Codeium-Csrf-Token') == os.environ['ANTIGRAVITY_SERVER_CSRF_TOKEN']
        d = os.environ['AST'].encode() if ok else b'{}'; self.send_response(200 if ok else 403); self.send_header('Content-Length', str(len(d))); self.end_headers(); self.wfile.write(d)
s = http.server.ThreadingHTTPServer(('127.0.0.1', 0), H)
if os.environ.get('TLS'):
    c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain('/ca/self.pem', '/ca/self.key'); s.socket = c.wrap_socket(s.socket, server_side=True)
s.serve_forever()
"""
for i, (st, tls) in enumerate(
    [
        (dict(userStatus=dict(planStatus=dict(planInfo=dict(planName='Ultra')))), ''),
        (dict(userStatus=dict(userTier=dict(name='Pro'))), '1'),
        (dict(userStatus=dict(g1Tier='G1_ULTRA_LITE_TIER')), ''),
        (dict(userStatus=dict(cascadeModelConfigData=dict(errorMessage='You are not logged in'))), ''),
    ]
):
    case(
        f'native agy plan {i} {"https" if tls else "http"}',
        nat,
        files={**accounts(N('agy', 'antigravity')), 'agy.json': AG[0], 'bin/agy': (AP, 0o755)},
        env={'AST': json.dumps(st), 'TLS': tls},
    )
M = lambda **k: dict(kind='percentage', slot='session', label='S', used_percent=5, **k)
for i, j in enumerate(
    [
        dict(plan='P', metrics=[M()]),
        dict(metrics=[M(), dict(kind='text', slot='weekly', label='L', text='hi', used_percent=None)]),
        dict(plan='P', metrics=None),
        {},
        dict(metrics=[{**M(), 'slot': 'x'}]),
        dict(metrics=[{**M(), 'kind': 'x'}]),
        dict(metrics=[{**M(), 'used_percent': 101}]),
        'nope',
    ]
):
    case(
        f'native json {i}',
        nat,
        files={
            **accounts(N('json', 'claude', executable='/h/u/ad.sh', args=['a b', '$HOME'], env={'EXTRA': 'x y'})),
            'ad.json': j,
            'ad.sh': sh('echo "$1|$2|$EXTRA" >> /h/u/ad.log; cat /h/u/ad.json'),
        },
    )
case(
    'native json fails',
    nat,
    files={**accounts(N('json', 'claude', executable='/h/u/ad.sh')), 'ad.sh': sh('echo secret; exit 1')},
)
case(
    'native json slow',
    nat,
    files={
        **accounts(N('json', 'claude', executable='/h/u/ad.sh', timeout_seconds=1)),
        'ad.sh': sh('sleep 30 & sleep 30'),
    },
)
case(
    'native json huge',
    nat,
    files={**accounts(N('json', 'claude', executable='/h/u/ad.sh')), 'ad.sh': sh('head -c 2000000 /dev/zero')},
)


# updates
def tgz(name='check-usage', data=b'#!/bin/sh\necho new\n', **k):
    b = io.BytesIO()
    t = tarfile.open(fileobj=b, mode='w:gz')
    for n, d, ty in k.get('more', []) + [(name, data, tarfile.REGTYPE)]:
        i = tarfile.TarInfo(n)
        i.size = len(d) if ty == tarfile.REGTYPE else 0
        i.type = ty
        i.mode = 0o755
        i.linkname = d.decode() if ty != tarfile.REGTYPE else ''
        t.addfile(i, io.BytesIO(d) if ty == tarfile.REGTYPE else None)
    t.close()
    return b.getvalue()


A = 'check-usage-linux-amd64.tar.gz'
SU = 'check-usage-SHA256SUMS.txt'
R = 'github.com/McMelonTV/check-usage/releases'
API = 'GET api.github.com/repos/McMelonTV/check-usage/releases/'


def rel(z=None, sums=None, digest=None, tag='v99', assets=True, **o):
    z = z or tgz()
    h = hashlib.sha256(z).hexdigest()
    B = f'https://{R}/download/{tag}/'
    j = dict(
        tag_name=tag,
        html_url=f'https://{R}/tag/{tag}',
        assets=[
            dict(name=A, browser_download_url=B + A, **({'digest': digest.replace('H', h)} if digest else {})),
            *([] if sums == '' else [dict(name=SU, browser_download_url=B + SU)]),
        ]
        if assets
        else [],
    )
    return {
        API + 'latest': (200, j),
        API + 'tags/' + tag: (200, j),
        f'GET {R}/download/{tag}/{A}': (200, z),
        f'GET {R}/download/{tag}/{SU}': (200, (sums or f'{h}  {A}\n').replace('H', h)),
        f'GET {R}/latest': (302, '', {'Location': f'https://{R}/tag/{tag}'}),
        **o,
    }


def upd(*args, dest='opt/check-usage', env={}, pre=None, umask=0o022):
    def go(r):
        d = f'{H}/{dest}'
        os.makedirs(os.path.dirname(d), exist_ok=True)
        shutil.copy(r.b, d)
        os.chmod(d, 0o755)
        old, r.b = r.b, d
        if pre:
            pre(d)
        os.umask(umask)
        try:
            r.cmd(['update', *args], env=env)
        finally:
            r.b = old
            os.umask(0o022)
        if os.path.getsize(d) > 100000:
            os.remove(d)
            open(d + '.unchanged', 'w').close()

    return go


case('update check', upd('--check'), routes=rel)
case('update current', upd(), routes=lambda: rel(tag='v20'))
case('update check current', upd('--check'), routes=lambda: rel(tag='v20'))
case('update ok', upd(), routes=rel)
case('update strict umask', upd(umask=0o077), routes=rel)
case('update force', upd('--force'), routes=lambda: rel(tag='v20'))
case('update tag', upd('--version', 'v99'), routes=rel)
case('update no tag', upd('--version', 'v1 x'), routes=rel)
case('update cu there', upd(pre=lambda d: open(os.path.dirname(d) + '/cu', 'w').write('mine')), routes=rel)
case('update other name', upd(dest='opt/cux'), routes=rel)
case('update bad sum', upd(), routes=lambda: rel(sums='0' * 64 + f'  {A}\n'))
case('update sum missing', upd(), routes=lambda: rel(sums='abc  x\n'))
case('update no sums', upd(), routes=lambda: rel(sums=''))
case('update digest only', upd(), routes=lambda: rel(sums='', digest='sha256:H'))
case('update digest conflict', upd(), routes=lambda: rel(digest='sha256:' + '1' * 64))
case('update no asset', upd(), routes=lambda: rel(assets=False))
case('update sums 404', upd(), routes=lambda: rel(**{f'GET {R}/download/v99/{SU}': (404, 'gone')}))
case('update asset 500', upd(), routes=lambda: rel(**{f'GET {R}/download/v99/{A}': (500, 'x')}))
case('update limited', upd(), routes=lambda: rel(**{API + 'latest': (403, 'rate limit')}))
case('update limited twice', upd(), routes=lambda: rel(**{API + 'latest': (429, 'x'), f'GET {R}/latest': (500, 'y')}))
case('update api 404', upd(), routes=lambda: rel(**{API + 'latest': (404, 'z')}))
case(
    'update web bad tag',
    upd(),
    routes=lambda: rel(**{API + 'latest': (503, ''), f'GET {R}/latest': (302, '', {'Location': '/login'})}),
)
case('update token', upd(env={'GH_TOKEN': 'tok'}), routes=rel)
case('update json bad', upd(), routes=lambda: rel(**{API + 'latest': (200, 'x')}))
case('update empty', upd(), routes=lambda: rel(z=tgz(data=b'')))
case('update not in archive', upd(), routes=lambda: rel(z=tgz('other')))
case('update nested', upd(), routes=lambda: rel(z=tgz('dir/check-usage')))
case('update traversal', upd(), routes=lambda: rel(z=tgz('../check-usage')))
case('update link', upd(), routes=lambda: rel(z=tgz('other', more=[('check-usage', b'/etc/passwd', tarfile.SYMTYPE)])))
case('update damaged', upd(), routes=lambda: rel(z=b'\x1f\x8bnope'))
case(
    'update http url',
    upd(),
    routes=lambda: rel(
        **{
            API + 'latest': (
                200,
                dict(
                    tag_name='v99',
                    html_url='',
                    assets=[dict(name=A, browser_download_url='http://github.com/x', digest='sha256:' + 'a' * 64)],
                ),
            )
        }
    ),
)
case(
    'update redirected',
    upd(),
    routes=lambda: rel(
        **{
            f'GET {R}/download/v99/{A}': (302, '', {'Location': 'https://api.github.com/blob'}),
            'GET api.github.com/blob': (200, tgz()),
        }
    ),
)
case(
    'update downgraded',
    upd(),
    routes=lambda: rel(**{f'GET {R}/download/v99/{A}': (302, '', {'Location': 'http://api.github.com/blob'})}),
)
MI = '.local/share/mise/installs/cu/20/check-usage'
mis = sh(
    'echo "mise $* $MISE_YES"; [ -z "$NOPE" ] || exit 4; [ -z "$UP" ] || { mkdir -p /h/u/.local/share/mise/installs/cu/99; cp /h/u/new /h/u/.local/share/mise/installs/cu/99/check-usage; ln -sfn 99 /h/u/.local/share/mise/installs/cu/latest; }'
)
lat = lambda d: (
    os.path.lexists(os.path.dirname(os.path.dirname(d)) + '/latest')
    or os.symlink('20', os.path.dirname(os.path.dirname(d)) + '/latest')
)
MF = {
    'bin/mise': mis,
    'new': sh('echo new'),
    '.local/share/mise/installs/cu/.mise.backend.toml': 'short = "cu"\nfull = "github:McMelonTV/check-usage"\n',
}
case('mise held', upd(dest=MI, pre=lat), files=MF, routes=rel)
case('mise up', upd('--ignore-age', dest=MI, pre=lat, env={'UP': '1'}), files=MF, routes=rel)
case('mise fails', upd(dest=MI, pre=lat, env={'NOPE': '1'}), files=MF, routes=rel)
case('mise tag', upd('--version', 'v99', dest=MI, pre=lat), files=MF, routes=rel)
case('mise force', upd('--force', dest=MI, pre=lat), files=MF, routes=rel)
case('mise missing', upd(dest=MI, pre=lat), files={k: v for k, v in MF.items() if 'mise.b' in k}, routes=rel)
SL = lambda k: good(**{k: (200, dict(device_auth_id='d', user_code='u', interval='1'), {'SLEEP': 1})})


def timedrun(*a):
    def go(r):
        t = time.time()
        r.cmd(list(a))
        r.note('took', f'{(time.time() - t):.0f} s')

    return go


case(
    'zz timeout api short',
    timedrun('server', 'api', '--timeout', '1', 'usage.get'),
    files=accounts(GO),
    routes=lambda: SL('GET opencode.ai/zen/go/v1/usage'),
)
case(
    'zz timeout api long',
    timedrun('server', 'api', '--timeout', '9', 'usage.get'),
    files=accounts(GO),
    routes=lambda: SL('GET opencode.ai/zen/go/v1/usage'),
)
case(
    'zz timeout login',
    timedrun('server', 'accounts', 'login', '--provider', 'codex', '--timeout', '1'),
    routes=lambda: SL(D + 'usercode'),
)
