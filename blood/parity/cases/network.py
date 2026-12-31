from rig import *
from samples import *

J = {'Content-Type': 'application/json'}


def start(r, accts=True, **k):
    r.vars['w'] = r.cmd(['server', 'devices', 'create', 'reader'], show=False).strip()
    code = r.cmd(['server', 'pair', '--allow-account-changes', 'writer'], show=False).strip()
    r.serve(**k)
    r.vars['r'] = r.vars['w']
    s, b = r.http('POST', '/v1/pair', json.dumps({'code': code}), J)
    r.vars['w'] = json.loads(b)['token']
    r.vars['code'] = code


def rpc(r, m, p=None, who='w', raw=None, **k):
    body = (
        raw
        if raw is not None
        else json.dumps({'jsonrpc': '2.0', 'id': 7, 'method': m, **({'params': p} if p is not None else {})})
    )
    return r.http(
        'POST', '/v1/rpc', body, {**J, 'Authorization': 'Bearer {' + who + '}'}, label=f'rpc {who} {m} {p} {raw}', **k
    )


def http(r):
    start(r)
    W = {'Authorization': 'Bearer {w}'}
    r.http('POST', '/v1/pair', json.dumps({'code': r.vars['code']}), J)
    for p in (
        '/pair',
        '/pair/',
        '/pair?x=1',
        '/',
        '/v1/info',
        '/v1/info/',
        '/v1/quota',
        '/v1/rpc',
        '/v1/pair',
        '/nope',
        '/v1/info?a=b',
        '/../etc/passwd',
        '/v1/%69nfo',
    ):
        for m in ('GET', 'HEAD', 'POST', 'PUT', 'DELETE', 'OPTIONS', 'PATCH'):
            for h in ({}, W, {**W, 'Origin': 'https://evil.com'}):
                if m == 'GET' and p.startswith('/v1/quota') and h == W:
                    continue
                r.http(m, p, None, h, label=f'{m} {p} {sorted(h)}')
    for t in ('', 'x', 'a' * 32, 'a' * 32 + '.' + 'b' * 43, '../../x.' + 'b' * 43, '{w}x', '{w} ', ' {w}'):
        r.http('GET', '/v1/info', None, {'Authorization': 'Bearer ' + t}, label='token ' + t)
    r.http('GET', '/v1/info', None, {'Authorization': 'bearer {w}'})
    r.http('GET', '/v1/info', None, {'Authorization': 'Basic {w}'})
    for b in (
        '',
        '{',
        '[]',
        '{"code":"x"}',
        '{"code":"' + 'a' * 43 + '"}',
        '{"code":1}',
        '{"kode":"x"}',
        '{"code":"x"} {}',
        '{"code":null}',
        '"x"',
        'null',
    ):
        r.http('POST', '/v1/pair', b, J, label='pair ' + b)
    r.http('POST', '/v1/pair', '{"code":"x"}', {'Content-Type': 'text/plain'})
    r.http('POST', '/v1/pair', '{"code":"x"}', {'Content-Type': 'Application/JSON; charset=utf-8'})


case('http', http, files=accounts(CODEX, GO), routes=good)


def rpcs(r):
    start(r)
    for who in 'rw':
        for m, p in [
            ('rpc.discover', None),
            ('providers.list', {}),
            ('accounts.list', {}),
            ('accounts.list', {'x': 1}),
            ('usage.get', {'refresh': False}),
            ('resets.get', {'account': 'Work Codex', 'refresh': False}),
            ('resets.get', {'account': 'OpenCode'}),
            ('resets.get', {}),
            ('settings.get', {}),
            ('settings.set', {}),
            ('auth.device.begin', {'provider': 'codex'}),
            ('accounts.api_key.save', {'provider': 'deepseek', 'api_key': 'x'}),
            ('nope', {}),
            ('', {}),
            ('accounts.rename', {'account': 'OpenCode', 'new_name': 'Zed <b>&'}),
            ('accounts.rename', {'account': 'zed <b>&', 'new_name': 'work codex'}),
            ('accounts.rename', {'account': 'x'}),
            ('accounts.rename', {'account': '', 'new_name': ''}),
            ('accounts.rename', {'account': 'ghost', 'new_name': 'y'}),
            ('accounts.rename', []),
            ('accounts.remove', {'account': 'ghost'}),
        ]:
            rpc(r, m, p, who)
        rpc(r, 'usage.get', {'account': 'Work Codex'}, who)
        rpc(r, 'usage.get', {}, who)
        rpc(r, 'usage.get', {'account': 'ghost'}, who)
        rpc(r, 'usage.get', {'account': None, 'refresh': None}, who)
        rpc(r, 'resets.get', {'account': 'me@example.com'}, who)
        rpc(r, 'resets.get', {'account': 'Work Codex'}, who)
    for raw in (
        '{',
        '{}',
        '[]',
        '{"jsonrpc":"2.0","method":"accounts.list"}',
        '{"jsonrpc":"2.0","id":null,"method":"accounts.list"}',
        '{"jsonrpc":"1.0","id":1,"method":"accounts.list"}',
        '{"jsonrpc":"2.0","id":"a","method":"accounts.list","params":null}',
        '{"jsonrpc":"2.0","id":{"a":[1, 2]},"method":"accounts.list"}',
        '{"jsonrpc":"2.0","id":1,"method":"accounts.list","extra":1}',
        '{"jsonrpc":"2.0","id":1,"method":5}',
        '{"jsonrpc":"2.0","id":1,"method":"accounts.list"}x',
    ):
        rpc(r, 'raw', None, 'w', raw)
    r.http('POST', '/v1/rpc', '{}', {'Authorization': 'Bearer {w}'})
    rpc(r, 'accounts.remove', {'account': 'c' * 24})
    rpc(r, 'accounts.list', {})


case('rpc', rpcs, files=accounts(CODEX, GO, CLAUDE, CURSOR), routes=good)


def quota(r):
    start(r)
    r.http('GET', '/v1/quota', None, {'Authorization': 'Bearer {r}'})


case('quota', quota, files=accounts(*ALL), routes=good)
case('quota broken', quota, files=accounts(CODEX, GO, {**DEEP, 'name': ''}), routes={})
case('quota empty', quota)
case(
    'quota slow',
    quota,
    files=accounts(GO),
    routes=lambda: good(**{'GET opencode.ai/zen/go/v1/usage': (200, {}, {'SLEEP': 1})}),
)


def client(r):
    start(r)
    r.cmd(['accounts', 'list'])
    r.cmd(['--plain'])
    r.cmd(['resets', 'Work Codex'])
    r.cmd(['resets', 'claude'])
    r.cmd(['resets', 'OpenCode'])
    r.cmd(['accounts', 'rename', 'OpenCode', 'Nu'])
    r.cmd(['accounts', 'rename', 'x'])
    r.cmd(['accounts', 'remove', 'nu'])
    r.cmd(['accounts', 'add'])
    r.cmd(['accounts', 'remove', 'nu'])
    r.cmd(['api', 'usage.get', '{"refresh":false}'], js=True)
    r.cmd(['api', 'usage.get', '-'], stdin='{"refresh":false,"account":"Claude"}', js=True)
    r.cmd(['api', 'usage.get', '{'])
    r.cmd(['api', 'nope'])
    r.cmd(['api', 'accounts.list', 'null'], js=True)
    r.cmd(
        ['connect', '--connection-file', 'c2.json'],
        stdin='http://127.0.0.1:8787\n'
        + r.cmd(['server', 'pair', '--url', 'https://usage.test.ts.net', 'tab'], show=False),
    )
    r.cmd(['accounts', '--connection-file', 'c2.json', 'list'])
    r.cmd(['accounts', '--connection-file', 'c2.json', 'remove', 'Claude'])
    code = r.cmd(['server', 'pair', 'tab2'], show=False).strip()
    open(H + '/code', 'w').write(code + '\n')
    r.cmd(['connect', '--url', 'http://127.0.0.1:8787/', '--pair-code-file', 'code', '--connection-file', 'c3.json'])
    r.cmd(['connect', '--url', 'http://127.0.0.1:8787', '--pair-code-file', 'code', '--connection-file', 'c4.json'])
    r.cmd(['connect', '--pair-code-file', 'none'])
    code = r.cmd(['server', 'pair', 'tab3'], show=False).strip()
    r.cmd(
        ['connect', '--connection-file', 'c5.json'],
        stdin=f'check-usage://pair?url=http%3A%2F%2F127.0.0.1%3A8787&code={code}\n',
    )
    for s in (
        '',
        '\n',
        'junk\ncode\n',
        'http://example.com\nx\n',
        'https://a.b/pair#x=1\n',
        'https://a.b/pre/pair#code=1\n',
        'check-usage://pair?url=x\n',
        'check-usage://other?url=https://a.b&code=1\n',
        'http://127.0.0.1:1/pair#code=abc\n',
        'http://127.0.0.1:8787\nwrong\n',
    ):
        r.cmd(['connect', '--connection-file', 'c9.json'], stdin=s)
    r.cmd(['server', 'devices', 'list'], show=False)


case(
    'client',
    client,
    files=accounts(CODEX, GO, CLAUDE, CURSOR, VERCEL, DEEP),
    routes=good,
    keep=lambda k: 'server-state' not in k,
)


def identity(r):
    start(r)
    r.cmd(['accounts', 'list'])
    p = H + '/.config/check-usage/client.json'
    c = json.load(open(p))
    for k in ({'server_id': 'other'}, {'token': 'bad'}, {'url': 'https://usage.test.ts.net'}):
        json.dump({**c, **k}, open(p, 'w'))
        r.cmd(['accounts', 'list'])
        r.cmd(['--plain'])


case(
    'identity',
    identity,
    files=accounts(GO),
    routes={'GET usage.test.ts.net/v1/info': (502, 'bad gateway'), 'POST usage.test.ts.net/v1/rpc': (200, '{}')},
)
case(
    'revoked',
    lambda r: (
        start(r),
        r.cmd(['server', 'devices', 'revoke', 'writer']),
        rpc(r, 'accounts.list'),
        rpc(r, 'accounts.list', None, 'r'),
    ),
    files=accounts(GO),
    routes=good,
)


def background(r):
    r.serve()
    time.sleep(1.5)


case('background refresh', background, files=accounts(*ALL), routes=good)
case('background errors', background, files=accounts(CODEX, GO), routes={})
case('port taken', lambda r: (r.serve(), r.cmd(['server', 'serve'])))


def lines(r):
    q = [
        '',
        '  ',
        '{',
        '{}',
        '[]',
        '5',
        '{"jsonrpc":"2.0","id":1,"method":"accounts.list"}',
        '{"jsonrpc":"2.0","method":"accounts.list"}',
        '{"jsonrpc":"2.0","id":2}',
        '{"jsonrpc":"2.0","id":3,"method":7}',
        '{"jsonrpc":"1","id":4,"method":"x"}',
        '{"jsonrpc":"2.0","id":"s","method":"nope"}',
    ]
    r.cmd(['server', 'api', 'serve'], stdin='\n'.join(q) + '\n')


case('api serve', lines, files=accounts(GO))
P = [
    ('rpc.discover', {}),
    ('rpc.discover', {'a': 1}),
    ('settings.get', {}),
    (
        'settings.set',
        {
            'usage_display': 'remaining',
            'auto_refresh_seconds': 31,
            'usage_layout': 'tiles',
            'lab_tiles': True,
            'show_bar': False,
        },
    ),
    ('settings.set', {'zz': 1}),
    ('settings.set', {'show_bar': 'x'}),
    ('settings.get', {}),
    ('accounts.api_key.save', {}),
    ('accounts.api_key.save', {'provider': 'codex', 'api_key': 'x'}),
    ('accounts.api_key.save', {'provider': 'deepseek', 'api_key': ' x '}),
    ('accounts.api_key.save', {'provider': 'deepseek', 'api_key': 'x'}),
    ('accounts.api_key.save', {'provider': 'vercel-token-pass', 'api_key': 'x', 'name': ' V '}),
    ('accounts.api_key.save', {'provider': 'cursor', 'api_key': 'n', 'account': 'opencode'}),
    ('accounts.api_key.save', {'provider': 'opencode-go', 'api_key': 'n', 'account': 'opencode'}),
    ('accounts.api_key.save', {'provider': 'opencode-go', 'api_key': 'n', 'account': 'zzz'}),
    ('resets.get', {'account': 'opencode'}),
    ('accounts.remove', {'account': 'deepseek 2'}),
    ('accounts.remove', {}),
    ('accounts.list', {}),
    *[
        (m, p)
        for m in ('auth.device.begin', 'auth.oauth.begin', 'auth.browser.begin')
        for p in ({}, {'provider': 'x"y'}, {'z': 1})
    ],
    *[
        (m, p)
        for m in ('auth.device.poll', 'auth.oauth.complete', 'auth.browser.poll')
        for p in (
            {},
            {'session_id': 's', 'user_code': 'u'},
            {'provider': 'nah', 'session_id': 's', 'user_code': 'u', 'code': 'c'},
        )
    ],
    ('auth.oauth.complete', {'provider': 'claude', 'session_id': 'bad', 'code': 'c'}),
    ('auth.oauth.complete', {'provider': 'claude', 'session_id': 'a.b', 'code': '#'}),
    ('auth.oauth.complete', {'provider': 'claude', 'session_id': 'a.b', 'code': 'c#z'}),
    ('auth.browser.poll', {'provider': 'cursor', 'session_id': 'x'}),
]


def local(r):
    for m, p in P:
        r.cmd(['server', 'api', m, json.dumps(p)], js=True)
    r.cmd(['server', 'api', '--pretty', 'accounts.list'])
    r.cmd(['server', 'api', 'accounts.list', '{'])
    r.cmd(['server', 'api', 'accounts.list', '-'], stdin='')
    r.cmd(['server', 'api', 'serve', 'x'])
    r.cmd(['server', 'api', '--accounts-file', 'none.json', '--cache-dir', 'cc', 'accounts.list'])


case('local api', local, files=accounts(GO, CODEX))
