from rig import *
from samples import *


def each(name, cmds, **k):
    for c in cmds:
        case(f'{name}: {" ".join(c)[:70]}', lambda r, c=c: r.cmd(c), **k)


each(
    'help',
    [
        ['-h'],
        ['--help'],
        ['help'],
        ['bogus'],
        ['--bogus'],
        ['-version'],
        ['--version'],
        ['version'],
        ['version', 'x'],
        ['version', '-h'],
        ['--timeout', 'x', '--plain'],
        ['--timeout'],
        ['--plain=maybe'],
        ['---x'],
        ['-=x'],
        ['--plain'],
        ['connect', '-h'],
        ['connect', 'x'],
        ['connect', '--nope'],
        ['accounts'],
        ['accounts', '-h'],
        ['accounts', 'list'],
        ['resets'],
        ['resets', '-h'],
        ['api'],
        ['api', '-h'],
        ['api', '--zz'],
        ['update', '-h'],
        ['update', 'x'],
        ['update', '--zz'],
        ['server'],
        ['server', '-h'],
        ['server', 'help'],
        ['server', 'nope'],
        ['server', 'setup'],
        ['server', 'setup', 'x'],
        ['server', 'init', 'x'],
        ['server', 'serve', 'x'],
        ['server', 'pair', '-h'],
        ['server', 'pair', 'a', 'b'],
        ['server', 'devices', '-h'],
        ['server', 'devices', 'x'],
        ['server', 'devices', 'create'],
        ['server', 'devices', 'revoke'],
        ['server', 'devices', 'create', '-x'],
        ['server', 'service'],
        ['server', 'service', 'x'],
        ['server', 'service', 'status'],
        ['server', 'service', 'install'],
        ['server', 'service', 'uninstall'],
        ['server', 'api'],
        ['server', 'api', '-h'],
        ['server', 'api', 'a', '{', 'c'],
        ['server', 'accounts'],
        ['server', 'accounts', 'help'],
        ['server', 'accounts', 'x'],
        *[['server', 'accounts', c, '-h'] for c in ('list', 'add', 'login', 'reauth', 'remove', 'rename', 'native')],
        *[
            ['server', 'accounts', c, 'x', 'y', 'z']
            for c in ('list', 'add', 'login', 'reauth', 'remove', 'rename', 'native')
        ],
    ],
)
A = accounts(CODEX, CLAUDE, DEEP, {**GO, 'name': 'Twin'}, {**FIRE, 'name': 'twin'}, CURSOR)
s = ['server', 'accounts']
each(
    'accounts',
    [
        s + x
        for x in (
            ['list'],
            ['list', '--accounts-file', 'other.json'],
            ['rename', 'claude', 'New "n"\t'],
            ['rename', 'me@example.com', 'X'],
            ['rename', 'twin', 'X'],
            ['rename', 'claude', 'TWIN'],
            ['rename', 'claude', ' '],
            ['rename', 'nobody', 'x'],
            ['remove', 'Claude'],
            ['remove', '日本 "Deep"'],
            ['remove', 'nobody'],
            ['remove', 'b' * 24],
            ['add'],
            ['add', '--provider', 'nope'],
            ['add', '--provider', 'codex'],
            ['add', '--provider', 'claude', '--api-key', 'k'],
            ['add', '--provider', 'antigravity'],
            ['add', '--provider', 'deepseek'],
            ['add', '--provider', 'deepseek', '--api-key', ' k '],
            ['add', '--provider', 'deepseek', '--api-key', 'k', '--name', 'claude'],
            ['add', '--provider', 'opencode-go', '--api-key', 'k'],
            ['add', '--provider', 'vercel-token-pass', '--api-key', 'k'],
            ['add', '--provider', 'vercel', '--api-key-env', 'KK'],
            ['add', '--provider', 'vercel', '--api-key-env', 'NONE'],
            ['add', '--provider', 'vercel', '--api-key-env', 'KK', '--api-key', 'z'],
            ['add', '--provider', ' cursor', '--api-key', 'z'],
            ['reauth', 'Work Codex', '--api-key', 'x'],
            ['reauth', '--api-key', 'x', 'Work Codex'],
            ['reauth', '--api-key', 'x', '日本 "Deep"'],
            ['reauth', '日本 "Deep"'],
            ['reauth', '--timeout', '3', '日本 "Deep"'],
            ['reauth', '--auth-flow', 'x', 'Work Codex'],
            ['reauth', '--auth-flow', 'device', 'Claude'],
            ['reauth', '--auth-flow', 'device', 'Cursor'],
            ['reauth', '--api-key', 'new', 'Cursor'],
            ['reauth', 'nobody'],
            ['login'],
            ['login', '--provider', 'nope'],
            ['login', '--provider', 'deepseek'],
            ['login', '--provider', 'antigravity'],
            ['login', '--provider', 'claude', '--auth-flow', 'device'],
            ['login', '--provider', 'codex', '--auth-flow', 'zzz'],
            ['login', '--provider', 'cursor', '--auth-flow', 'device'],
            ['native'],
            ['native', '--driver', 'zz'],
            ['native', '--driver', 'agy'],
            ['native', '--driver', 'agy', '--name', 'claude'],
            ['native', '--driver', 'codex', '--config-dir', 'cfg/../x', '--name', 'N'],
            ['native', '--driver', 'agy', '--config-dir', 'x'],
            ['native', '--driver', 'codex', '--fallback'],
            ['native', '--driver', 'codex', '--fallback', '--account', 'Work Codex'],
            ['native', '--driver', 'codex', '--account', 'me@example.com'],
            ['native', '--driver', 'codex', '--account', 'Claude'],
            ['native', '--driver', 'json', '--provider', 'claude'],
            ['native', '--driver', 'json', '--provider', 'claude', '--executable', '/x'],
            ['native', '--source-file', 'nf.json'],
            ['native', '--source-file', 'src.json', '--provider', 'claude', '--name', 'J'],
            ['native', '--driver', 'codex', '--provider', 'nope'],
        )
    ],
    files={
        **A,
        'src.json': dict(
            driver='json', executable='/bin/x', args=['a'], env={'A': 'b'}, timeout_seconds=5, refresh_seconds=9
        ),
    },
    env={'KK': 'envkey', 'DEEPSEEK_API_KEY': 'dsenv'},
)
case(
    'accounts empty',
    lambda r: [
        r.cmd(s + x)
        for x in (
            ['list'],
            ['remove', 'x'],
            ['rename', 'x', 'y'],
            ['add', '--provider', 'fireworks', '--api-key', 'k'],
            ['list'],
        )
    ],
)
case(
    'accounts damaged',
    lambda r: [r.cmd(s + x) for x in (['list'], ['remove', 'x'])],
    files={C + 'accounts.json': '{"accounts": [}'},
)


def pairing(r):
    r.cmd(['server', 'init'])
    r.cmd(['server', 'init'])
    r.cmd(['server', 'devices'])
    r.cmd(['server', 'pair', 'phone', '--allow-account-changes'])
    r.cmd(['server', 'pair', '--url', 'http://x.com', 'p'])
    r.cmd(['server', 'pair', '--url', 'https://usage.test.ts.net/', '--name', 'p'])
    r.cmd(['server', 'pair', '--out', 'code.txt'])
    r.cmd(['server', 'pair', '--out', 'code.txt'])
    r.cmd(['server', 'pair', '--name', 'x' * 101])
    r.cmd(['server', 'pair', '--name', 'a', 'b'])
    r.vars['tok'] = r.cmd(['server', 'devices', 'create', 'Panes']).strip()
    time.sleep(1.1)
    r.cmd(['server', 'devices', 'create', 'panes'])
    r.cmd(['server', 'devices', 'list'])
    r.cmd(['server', 'devices', '--json'], js=True)
    r.cmd(['server', 'devices', 'revoke', 'panes'])
    r.cmd(['server', 'devices', 'revoke', 'nah'])
    r.cmd(['server', 'devices', 'revoke', 'a' * 32])
    r.cmd(['server', '--config', 'x/srv.json', 'devices'])


case('pairing', pairing)
for i, bad in enumerate(
    [
        '{',
        '{}',
        '[]',
        '{"server_id":"a","accounts_file":"a","cache_dir":"b","state_dir":"c","listen":"0.0.0.0:1"}',
        '{"server_id":"a","accounts_file":"a","cache_dir":"b","state_dir":"c","listen":"127.0.0.1"}',
        '{"server_id":"a","accounts_file":"a","cache_dir":"b","state_dir":"c","listen":"localhost:80"}',
        '{"server_id":"a","accounts_file":"a","cache_dir":"b","state_dir":"c","listen":"100.64.0.1:80"}',
        '{"server_id":"a","accounts_file":"a","cache_dir":"b","state_dir":"c","listen":"[::1]:80"}',
        '',
    ]
):
    case(f'config {i}', lambda r: r.cmd(['server', 'devices']), files={C + 'server.json': bad})
for i, bad in enumerate(
    [
        '{',
        '{}',
        '{"url":"http://evil.com","token":"t"}',
        '{"url":"https://a.b/x","token":"t"}',
        '{"url":"https://a.b"}',
        '{"url":"http://127.0.0.1:9","token":"t","server_id":"s"}',
    ]
):
    case(f'client {i}', lambda r: [r.cmd(['accounts', 'list']), r.cmd(['--plain'])], files={C + 'client.json': bad})
