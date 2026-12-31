from rig import *
from samples import *


def sh(body):
    return ('#!/bin/sh\n' + body, 0o755)


# Real tools print warnings next to their answer.
LOG = 'echo "$(basename $0) $*" >> /h/u/calls.log\necho "Warning: versions differ" >&2\n'
SYS = sh(
    LOG
    + """case "$*" in *is-active*) [ -e /h/u/active ];; *"enable --now"*) [ -z "$SDFAIL" ] || { echo "no bus"; exit 1; }; touch /h/u/active;; *disable*) rm -f /h/u/active;; *MainPID*) echo ${MP:-0};; *status*) echo "● check-usage.service"; [ -e /h/u/active ] || exit 3;; esac"""
)
LC = sh(
    LOG
    + """case "$1" in show-user) [ -e /h/u/linger ] && echo yes || echo no;; enable-linger) [ -z "$LFAIL" ] && touch /h/u/linger;; esac"""
)
TS = sh(
    LOG
    + """case "$*" in "serve status --json") [ -e /h/u/served ] && echo '{"Web":{"box.tail1.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:8787"}}}}}' || echo '{}';; "status --json") echo '{"Self":{"DNSName":"box.tail1.ts.net."}}';; "serve --bg"*) [ -z "$TSFAIL" ] || { echo "access denied"; exit 1; }; [ -n "$TSQUIET" ] || touch /h/u/served;; esac"""
)
AGY = sh('exit 1')
FULL = {'bin/systemctl': SYS, 'bin/loginctl': LC, 'bin/tailscale': TS, 'bin/agy': AGY, 'bin/codex': AGY}


def setup(*talk, env={}):
    return lambda r: r.tty(['server', 'setup'], talk, env=env)


Y = ('Register it?', '\n')
NM = ('Display name', '\n')
END = ('Choose', '0\n')
EX = ('(tailscale serve', '\n')
SV = ('stays running?', '\n')
PQ = ('device now?', '\n')
DN = ('Device name', 'pixel\n')
WR = ('accounts?', 'y\n')
case('setup full', setup(Y, NM, Y, ('Display name', 'Work AI\n'), END, EX, SV, PQ, DN, WR), files=FULL)
case(
    'setup again',
    lambda r: (setup(Y, NM, Y, NM, END, EX, SV, ('device now?', 'n\n'))(r), setup(END, SV, ('device now?', 'no\n'))(r)),
    files=FULL,
)
case('setup bare', setup(END, PQ, DN, ('accounts?', '\n')))
case(
    'setup failures',
    setup(
        ('Register it?', 'n\n'),
        ('Register it?', 'n\n'),
        END,
        EX,
        SV,
        ('device now?', 'n\n'),
        env={'TSFAIL': '1', 'SDFAIL': '1'},
    ),
    files=FULL,
)
case(
    'setup no linger',
    setup(
        ('Register it?', 'n\n'),
        ('Register it?', 'n\n'),
        END,
        ('(tailscale serve', 'n\n'),
        SV,
        ('device now?', 'n\n'),
        env={'LFAIL': '1'},
    ),
    files=FULL,
)
case(
    'setup quiet tailscale',
    setup(
        ('Register it?', 'n\n'),
        ('Register it?', 'n\n'),
        END,
        EX,
        ('stays running?', 'n\n'),
        ('device now?', 'n\n'),
        env={'TSQUIET': '1'},
    ),
    files=FULL,
)


def menu(*x):
    return setup(*x, ('Choose', '\n'), ('device now?', 'n\n'))


case(
    'menu keys',
    menu(
        ('Choose', '3\n'),
        ('Display name', '\n'),
        ('hidden)', 'k1\n'),
        ('Choose', 'deepseek\n'),
        ('Display name', 'Deep\n'),
        ('environment?', '\n'),
        ('Choose', '7\n'),
        ('Display name', '\n'),
        ('hidden)', '\n'),
        ('Choose', '8\n'),
        ('Display name', 'deep\n'),
        ('hidden)', 'k\n'),
        ('Choose', 'zz\n'),
    ),
    env={'DEEPSEEK_API_KEY': 'envkey'},
)
case(
    'menu native',
    menu(
        ('Choose', '5\n'),
        ('OAuth login)', '\n'),
        NM,
        ('Choose', '6\n'),
        ('Display name', 'openai\n'),
        ('Choose', '6\n'),
        NM,
    ),
)
case('menu claude', menu(('Choose', '1\n'), ('(optional)', 'Cl\n'), ('signing in: ', 'abc\n')), routes=good)
case('menu claude bad', menu(('Choose', '1\n'), ('(optional)', '\n'), ('signing in: ', '#\n')), routes=good)
case('menu closes', setup(('Choose', '\x04')))
case('setup closes early', setup(('Register it?', '\x04')), files=FULL)
add = lambda *x, **k: lambda r: (r.tty(['server', 'accounts', 'add'], x), r.cmd(['server', 'accounts', 'list']))
for i, x in enumerate(
    [
        [('[1-8]', '1\n'), NM],
        [('[1-8]', '2\n'), ('OAuth login)', 'y\n'), NM],
        [('[1-8]', '5\n'), NM, ('hidden)', 'kk\n')],
        [('[1-8]', 'vercel\n'), NM, ('hidden)', '\n')],
        [('[1-8]', '4\n'), ('API key)', 'n\n'), NM, ('hidden)', 'c\n')],
        [('[1-8]', '9\n')],
        [('[1-8]', '\n')],
        [('[1-8]', '\x04')],
    ]
):
    case(f'add menu {i}', add(*x))
case(
    'add prompt', lambda r: r.tty(['server', 'accounts', 'add', '--provider', 'deepseek'], [('hidden)', ' s3cret \n')])
)
case(
    'add prompt env',
    lambda r: r.tty(
        ['server', 'accounts', 'add', '--provider', 'deepseek'], [('environment?', 'n\n'), ('hidden)', 'x\n')]
    ),
    env={'DEEPSEEK_API_KEY': 'e'},
)
case(
    'reauth prompt',
    lambda r: r.tty(['server', 'accounts', 'reauth', 'opencode'], [('hidden)', 'nk\n')]),
    files=accounts(GO),
)
case(
    'pair tty',
    lambda r: (
        r.tty(['server', 'pair'], [('laptop)', '\n')]),
        r.tty(['server', 'pair', 'phone', '--url', 'https://homelab.tail1234.ts.net:8443'], []),
        r.tty(['server', 'pair', 'phone', '--no-qr'], []),
        r.tty(['server', 'pair', '--code-only'], []),
        r.tty(['server', 'pair', 'x', '--no-qr'], [], env={'NO_COLOR': '1'}),
    ),
)
case('pair tty nocolor', lambda r: r.tty(['server', 'pair', 'x', '--url', 'https://a.b'], [], env={'NO_COLOR': '1'}))
case('pair tty served', lambda r: r.tty(['server', 'pair', 'x'], []), files={**FULL, 'served': ''})
case('pair tty dns', lambda r: r.tty(['server', 'pair', 'x'], []), files=FULL)
SC = lambda *a, env={}: lambda r: [r.cmd(['server', 'service', x], env=env) for x in a]
case('service', SC('install', 'status', 'install', 'uninstall', 'status'), files=FULL)
case(
    'service custom',
    lambda r: r.cmd(['server', '--config', '/h/u/my "cfg"%/s.json', 'service', 'install']),
    files=FULL,
    env={'PATH': '/h/u/bin:/b:/x y"%'},
)
case('service fails', SC('install', env={'SDFAIL': '1'}), files=FULL)
case('service linger fails', SC('install', 'status', env={'LFAIL': '1'}), files=FULL)
case('service no user', SC('install'), files=FULL, env={'USER': ''})


def first(r):
    r.tty(['--connection-file', 'c.json'], [('URL): ', 'http://127.0.0.1:9\n'), ('code: ', 'x\n')])


case('first run', first)
case('first run empty', lambda r: r.tty([], [('URL): ', '\n')]))


def auto(r):
    r.cmd(['server', 'init'])
    r.serve()
    r.cmd(['accounts', 'list'])
    r.cmd(['--plain'])
    r.cmd(['server', 'devices'])


case('auto connect', auto, files=accounts(GO), routes=good)
case(
    'connect tty',
    lambda r: (
        r.serve(),
        r.vars.update(c=r.cmd(['server', 'pair', 'z'], show=False).strip()),
        r.tty(['connect'], [('URL): ', 'http://127.0.0.1:8787\n'), ('code: ', '{c}\n')]),
    ),
)
