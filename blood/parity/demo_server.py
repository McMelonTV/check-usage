"""A paired server with made-up accounts, for the dashboard cases.

LIMITED=n answers a forced refresh with n rate limited accounts. OLD=1 rejects a forced refresh, as servers before v22 do.
"""

import json, os, time, http.server

N = int(time.time())
H = 3600
D = 86400


def m(slot, used, left, scope=''):
    d = dict(kind='percentage', slot=slot, label=slot.upper(), used_percent=used, reset_at=N + left)
    if scope:
        d['scope'] = scope
    return d


def a(i, name, prov, plan, metrics, credits=None):
    r = dict(
        account=dict(id=str(i), name=name, provider=prov, plan_type=plan, auth_type='x'),
        fetched_at_epoch_millis=N * 1000,
        cached=False,
        metrics=metrics,
    )
    if credits is not None:
        r['snapshot'] = dict(windows=[], fetched_at_epoch_millis=N * 1000, credits=credits)
    return r


RES = [
    a(
        1,
        'Antigravity',
        'antigravity',
        'Pro',
        [
            m('session', 100, 54 * 60, 'Gemini'),
            m('weekly', 46, 6 * D + 7 * H, 'Gemini'),
            m('session', 0, 0, 'Claude/GPT'),
            m('weekly', 0, 0, 'Claude/GPT'),
        ],
    ),
    a(
        2,
        'Claude',
        'claude',
        'Pro',
        [m('session', 0, 4 * H), m('weekly', 100, 14 * H + 52 * 60)],
        dict(available_count=0),
    ),
    a(
        3,
        'Claude A',
        'claude',
        'Max',
        [m('session', 62, 3 * H), m('weekly', 30, 3 * D + 3 * H), m('monthly', 22, 3 * D + 3 * H, 'Fable weekly')],
        dict(available_count=2, earliest_expiry_epoch_seconds=N + 9 * D),
    ),
    a(
        4,
        'Codex Plus',
        'codex',
        'plus',
        [m('session', 28, 4 * H + 1800), m('weekly', 20, 6 * D + 18 * H)],
        dict(available_count=1, earliest_expiry_epoch_seconds=N + 3 * D),
    ),
    a(
        5,
        'Codex Team',
        'codex',
        'team',
        [m('session', 52, 4 * H + 1680), m('weekly', 73, 6 * D + 18 * H)],
        dict(available_count=0),
    ),
    a(
        6,
        'Cursor',
        'cursor',
        'Pro',
        [m('monthly', 84, 12 * D + 15 * H, 'Cursor models'), m('monthly', 100, 12 * D + 15 * H, 'Other models')],
    ),
    a(7, 'DeepSeek', 'deepseek', 'USD 18.40', []),
    a(8, 'Vercel', 'vercel', 'Token Pass', [m('session', 29, 101 * 60), m('monthly', 6, 30 * D + H)]),
]
if True:
    RES += [
        a(9, 'Work', 'antigravity', 'Pro', [m('session', 55, 2 * H, 'Gemini'), m('weekly', 95, D + H, 'Gemini')]),
        a(
            10,
            'OpenCode',
            'opencode-go',
            'Go',
            [m('session', 34, 2 * H), m('weekly', 65, 4 * D), m('monthly', 20, 20 * D)],
        ),
        a(11, 'DeepSeek 2', 'deepseek', '-', [dict(kind='text', slot='session', label='BALANCE', text='$12.40')]),
        a(12, 'Codex 日本語アカウント名前', 'codex', 'plus', [m('session', 99.7, H), m('weekly', 10, 5 * D)]),
        a(13, 'Codex Old', 'codex', 'plus', [m('session', 10, 3 * H), m('weekly', 60, 3 * D)]),
        a(14, 'Vercel Annual', 'vercel', 'Plus', [m('monthly', 50, 277 * D)]),
    ]
    RES[-2]['error'] = 'boom'
LIMITED = int(os.environ.get('LIMITED') or 0)
INFO = dict(server_id='demo', protocol_version='2.0', device=dict(id='d', name='desk', access='write'))


class S(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        d = json.dumps(INFO).encode()
        self.send_response(200)
        for k, v in {
            'X-Check-Usage-Server-ID': 'demo',
            'Content-Type': 'application/json',
            'Content-Length': str(len(d)),
        }.items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(d)

    def do_POST(self):
        b = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        if self.path == '/v1/pair':
            out = dict(server_id='demo', token='demo-token', device={})
        elif self.headers.get('Authorization') != 'Bearer demo-token':
            self.send_response(401)
            self.send_header('X-Check-Usage-Server-ID', 'demo')
            self.send_header('Content-Length', '0')
            self.end_headers()
            return
        elif b['method'] == 'accounts.rename':
            for r in RES:
                if r['account']['id'] == b['params']['account']:
                    r['account']['name'] = b['params']['new_name']
            out = dict(jsonrpc='2.0', id=b['id'], result=dict(action='renamed'))
        elif b['method'] == 'accounts.remove':
            RES[:] = [r for r in RES if r['account']['id'] != b['params']['account']]
            out = dict(jsonrpc='2.0', id=b['id'], result=dict(action='removed'))
        elif b['method'] == 'resets.get':
            time.sleep(0.6)
            r = [r for r in RES if r['account']['id'] == b['params']['account']][0]
            n = r['snapshot']['credits']['available_count']
            f = lambda t: time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(t))
            cr = [
                dict(
                    status='available',
                    title='Banked reset',
                    granted_at=f(N - (20 + i) * D),
                    expires_at=f(N + (9 + 5 * i) * D),
                )
                for i in range(n)
            ] + [
                dict(
                    status='redeemed',
                    title='Banked reset',
                    granted_at=f(N - 60 * D),
                    expires_at=f(N - 30 * D),
                    redeemed_at=f(N - 40 * D),
                )
            ]
            out = dict(
                jsonrpc='2.0',
                id=b['id'],
                result=dict(
                    account=r['account'], credits=dict(available_count=n, total_earned_count=n + 1, credits=cr)
                ),
            )
        elif b['params'].get('force') and os.environ.get('OLD'):
            out = dict(
                jsonrpc='2.0', id=b['id'], error=dict(code=-32602, message='Invalid params', data='json: unknown field')
            )
        elif b['params'].get('force') and LIMITED:
            out = dict(
                jsonrpc='2.0',
                id=b['id'],
                result=[
                    dict(r, rate_limited_until_epoch_millis=(N + 500 + i) * 1000) if i < LIMITED else r
                    for i, r in enumerate(RES)
                ],
            )
        else:
            time.sleep(1)
            out = dict(jsonrpc='2.0', id=b['id'], result=RES)
        d = json.dumps(out).encode()
        self.send_response(200)
        for k, v in {
            'X-Check-Usage-Server-ID': 'demo',
            'Content-Type': 'application/json',
            'Content-Length': str(len(d)),
        }.items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(d)


http.server.ThreadingHTTPServer(('127.0.0.1', int(os.environ.get('PORT') or 18787)), S).serve_forever()
