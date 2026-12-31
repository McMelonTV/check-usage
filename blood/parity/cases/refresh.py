import base64
from rig import *
from samples import *

J = {'Content-Type': 'application/json'}
IGNORE = 'oauth/profile'
key = lambda a: K + base64.urlsafe_b64encode(a['id'].encode()).decode().rstrip('=') + '.json'
old = lambda **k: dict(
    fetched_at=NOW - 60,
    next_fetch_at=NOW + 5000,
    plan_checked_at=NOW - 9,
    plan_type='Old',
    provider_usage=dict(plan='Old', metrics=[dict(kind='percentage', slot='session', label='SESSION', used_percent=1)]),
    **k,
)


def go(*params, spaced=True):
    def run(r):
        if spaced:
            t = r.cmd(['server', 'devices', 'create', 'x'], show=False).strip()
            r.cmd(['server', 'pair', 'y'], show=False).strip()
            r.serve()
            time.sleep(1.2)
            r.fake.log = []
        for p in params:
            b = json.dumps(dict(jsonrpc='2.0', id=1, method='usage.get', params=p))
            if spaced:
                r.http('POST', '/v1/rpc', b, {**J, 'Authorization': 'Bearer ' + t}, label=f'usage.get {p}')
            else:
                r.cmd(['server', 'api', 'usage.get', json.dumps(p)], js=True)

    return run


F = {'force': True}
for sp in (True, False):
    n = 'server' if sp else 'api'
    for a in ALL:
        case(
            f'{n} {a["provider"]} within interval',
            go({'refresh': True}, F, F, spaced=sp),
            ignore=IGNORE,
            files={**accounts(a), key(a): old()},
            routes=good,
        )
    for w, k in {
        'backoff': dict(backoff_until=NOW + 5000),
        'backoff over': dict(backoff_until=NOW - 5),
        'paid a bit': dict(force_paid_until=NOW + 100),
        'paid most': dict(force_paid_until=NOW + 330),
        'paid up': dict(force_paid_until=NOW + 480),
    }.items():
        for a in (CLAUDE, CODEX):
            case(
                f'{n} {a["provider"]} {w}',
                go(F, spaced=sp),
                ignore=IGNORE,
                files={**accounts(a), key(a): old(**k)},
                routes=good,
            )
    for a in ALL:
        case(
            f'{n} {a["provider"]} limited',
            go(F, F, {}, spaced=sp),
            ignore=IGNORE,
            files={**accounts(a), key(a): old()},
            routes={'*': (429, 'slow', {'Retry-After': '700'})},
        )
case(
    'all at once',
    go(
        F,
        {'force': None},
        {'force': True, 'account': 'Claude', 'refresh': False},
        {'force': 1},
        {'force': True, 'account': 'zz'},
    ),
    ignore=IGNORE,
    files={**accounts(*ALL), **{key(a): old() for a in ALL}},
    routes=good,
)
FB = {**CODEX, 'auth_data': {**CODEX['auth_data'], 'native_cli': dict(driver='codex', fallback=True)}}
RECENT = {**old(), 'fetched_at': NOW + 600, 'next_fetch_at': NOW - 5}
case('fallback due', go({}), ignore=IGNORE, files={**accounts(FB), key(FB): RECENT}, routes=good)
case(
    'fallback due fails',
    go({}),
    ignore=IGNORE,
    files={**accounts(FB), key(FB): {**old(), 'next_fetch_at': NOW - 5}},
    routes={'*': (500, 'x')},
)
case('fallback forced', go(F), ignore=IGNORE, files={**accounts(FB), key(FB): old()}, routes=good)


def client(r):
    r.serve()
    time.sleep(1.2)
    r.cmd(['--plain'])


case('plain', client, ignore=IGNORE, files=accounts(CLAUDE), routes=good)
