"""Presses the same keys in both dashboards and compares the screens cell by cell.

Keys are tmux names. `key*3` presses it three times, `text:abc` types, `click:x,y` clicks, `size:x,y` resizes,
`wait1.5` waits and `off` stops the server.
"""

import json
import os
import re
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor

import cells
from rig import BINS, ONLY, report

LAB = dict(lab_tiles=True, lab_cards=True)
ENV = {**os.environ, 'TERM': 'xterm-256color', 'TZ': 'Europe/Amsterdam'}
CASES = []


def case(name, size, keys='', **options):
    if ONLY in name:
        CASES.append((name, size, keys.split(), options))


def expand(keys):
    for key in keys:
        name, star, count = key.rpartition('*')
        yield from [name] * int(count) if star and count.isdigit() else [key]


def run(number, name, size, keys, settings=None, limited=0, old=False, first_wait=2.4):
    port = 20000 + number
    home = f'/h/{number}'
    width, height = size.split('x')

    def tmux(*args):
        return subprocess.run(
            ['tmux', '-L', f'case{number}', *args], env=ENV, check=True, capture_output=True, text=True
        ).stdout

    server_env = {**ENV, 'PORT': str(port), 'LIMITED': str(limited), 'OLD': '1' if old else ''}
    server = subprocess.Popen([sys.executable, '/parity/demo_server.py'], env=server_env, stderr=subprocess.DEVNULL)
    time.sleep(0.6)
    # Both start in the same second, so countdowns and the clock agree.
    for which, program in BINS.items():
        folder = f'{home}/{which}'
        os.makedirs(f'{folder}/client-display', mode=0o700)
        os.chmod(folder, 0o700)
        with open(f'{folder}/client.json', 'w', opener=lambda path, flags: os.open(path, flags, 0o600)) as f:
            json.dump(dict(url=f'http://127.0.0.1:{port}', token='demo-token', server_id='demo'), f)
        if settings:
            with open(f'{folder}/client-display/settings.json', 'w') as f:
                json.dump(settings, f)
        command = f'COLORTERM=truecolor {program} --connection-file {folder}/client.json; echo exit $?; sleep 1000'
        tmux('-f', '/dev/null', 'new-session', '-d', '-s', which, '-x', width, '-y', height, command)
    tmux('set', '-g', 'status', 'off')
    tmux('set', '-g', 'mouse', 'on')
    tmux('set', '-g', 'default-terminal', 'tmux-256color')
    tmux('set', '-ga', 'terminal-overrides', ',*:Tc')
    time.sleep(first_wait)

    for key in expand(keys):
        kind, _, value = key.partition(':')
        if key.startswith('wait'):
            time.sleep(float(key[4:]))
        elif key == 'off':
            server.kill()
        else:
            for which in BINS:
                target = ['-t', f'={which}:']
                if kind == 'text':
                    tmux('send-keys', *target, '-l', value)
                elif kind == 'click':
                    x, y = value.split(',')
                    tmux('send-keys', *target, '-l', f'\x1b[<0;{x};{y}M')
                    tmux('send-keys', *target, '-l', f'\x1b[<0;{x};{y}m')
                elif kind == 'size':
                    x, y = value.split(',')
                    tmux('resize-window', *target, '-x', x, '-y', y)
                else:
                    tmux('send-keys', *target, key)
        time.sleep(0.25)
    time.sleep(0.5)

    screens, saved = {}, {}
    for which in BINS:
        screen = tmux('capture-pane', '-e', '-t', f'={which}:', '-p')
        screen = re.sub(r'updated [0-9:]{8}', 'updated 00:00:00', screen)
        # Network errors are worded differently, up to the end of the line.
        screen = re.sub(r'(cannot reach usage server: ).*', r'\1...', screen)
        # The spinners do not start in the same millisecond.
        screens[which] = re.sub('[◜◝◞◟◠◡]', '◜', screen)
        try:
            with open(f'{home}/{which}/client-display/settings.json') as f:
                saved[which] = json.load(f)
        except FileNotFoundError:
            saved[which] = None
    tmux('kill-server')
    server.kill()
    server.wait()
    return cells.different(screens['go'], screens['blood']), saved['go'] == saved['blood'], screens


case('list', '124x60')
case('list-short', '124x24', 'Down*3')
case('list-tiny', '110x14', 'Down')
case('list-end', '124x30', 'G')
case('list-wide', '200x50', settings=dict(compact_mode=True))
case('add', '124x60', 'a')
case('reauth', '124x60', 'x')
case('reauth-short', '124x24', 'x')
case('rename', '124x60', 'Down e text:abc')
case('rename-saved', '124x60', 'Down e text:abc Enter wait2')
case('rename-empty', '124x60', 'e BSpace*26 Enter')
case('rename-esc', '124x60', 'e text:zz Escape')
case('remove1', '124x60', 'Down d')
case('remove2', '124x60', 'Down d*2 wait2')
case('remove-moved', '124x60', 'd Down')
case('help', '124x40', '?')
case('help-esc', '124x40', '? Escape')
case('help-click', '124x40', '? click:20,20')
case('help-key', '124x40', '? Down r')
case('tabs', '124x40', 'Tab')
case('tab-wrap', '124x40', 'Tab Left')
case('resets', '124x40', 'Tab Right wait1')
case('resets-loading', '124x40', 'Tab Right')
case('resets-down', '124x40', 'Tab Right wait1 Down*2')
case('resets-open', '124x40', 'Tab Right wait1 Tab Down Enter wait1')
case('resets-claim1', '124x40', 'Tab Right wait1 Tab Enter wait1 Enter')
case('resets-claim2', '124x40', 'Tab Right wait1 Tab Enter wait1 Enter*2')
case('resets-claim3', '124x40', 'Tab Right wait1 Tab Down Enter wait1 Down*2 Enter')
case('resets-left', '124x40', 'Tab Right wait1 Tab Enter wait1 Left')
case('resets-refresh', '124x40', 'Tab Right wait1 Tab r wait3')
case('resets-compact', '124x24', 'Tab Right wait1', settings=dict(compact_mode=True))
case('resets-short', '110x18', 'Tab Right wait1 Tab Down*2 Enter wait1 Down')
case('settings', '124x40', 'Tab Left Tab Down*3')
case(
    'settings-keys',
    '124x40',
    'Tab Left Tab Enter Down Enter Down Right*2 Down Space Down ] Down [ Down Right Down Left Down Enter Down Enter Down Enter',
)
case('settings-short', '124x20', 'Tab Left Tab Down*10')

# Terminals too short for everything: what gives way, and what stays.
for size in ('110x12', '110x13', '110x14', '110x16', '124x20'):
    for name, keys, options in (
        ('list', 'Down*3', {}),
        ('list-notice', 'Down*3 d', {}),
        ('list-offline', 'off r wait2 Down*3', {}),
        ('list-compact', 'Down*3', dict(settings=dict(compact_mode=True))),
        ('rename', 'e text:abc', {}),
        ('rename-notice', 'e BSpace*26 Enter', {}),
        ('resets', 'Tab Right wait1 Tab Down Enter wait1', {}),
        ('resets-claim', 'Tab Right wait1 Tab Down Enter wait1 Down*2 Enter', {}),
        ('resets-offline', 'Tab Right wait1 Tab Down Enter wait1 off r wait2', {}),
        ('resets-compact', 'Tab Right wait1 Tab Down*3 Enter wait1', dict(settings=dict(compact_mode=True))),
        ('settings', 'Tab Left Tab Down*9', {}),
        ('tiles', '', dict(settings=dict(usage_layout='tiles', **LAB))),
        ('cards', '', dict(settings=dict(usage_layout='cards', **LAB))),
    ):
        case(f'short {name} {size}', size, keys, **options)
case('short click account', '110x14', 'Down*5 click:10,8 wait1')
case('short click reset', '110x18', 'Tab Right wait1 Tab Down Enter wait1 Down*2 click:60,12')
case('short click reset account', '110x18', 'Tab Right wait1 Tab Down*3 wait1 click:10,8 wait1')

case('click-tab', '124x40', 'click:17,3 wait1')
case('click-settings', '124x40', 'click:26,3 click:119,8 click:10,6 click:113,11')
case('click-account', '124x60', 'click:10,12')
case('click-twice', '124x60', 'click:10,12*2')
case('click-credit', '124x40', 'click:17,3 wait1 click:60,10*2')
case('off', '124x40', 'off r wait2')
case('small', '80x20')
case('resize', '124x40', 'size:160,50 wait1')
case('tiles', '124x60', settings=dict(usage_layout='tiles', **LAB))
case('tiles-remaining', '102x24', 'G', settings=dict(usage_layout='tiles', usage_display='remaining', **LAB))
case(
    'tiles-color',
    '180x30',
    'Down*2',
    settings=dict(usage_layout='tiles', color_theme='colorblind', bar_fill='right', **LAB),
)
case('tiles-mono', '124x40', settings=dict(usage_layout='tiles', color_theme='monochrome', show_percent=False, **LAB))
case('tiles-noreset', '124x40', settings=dict(usage_layout='tiles', show_reset=False, **LAB))
case('tiles-tiny', '124x14', settings=dict(usage_layout='tiles', **LAB))
case('cards', '124x60', settings=dict(usage_layout='cards', **LAB))
case('cards-remaining', '102x24', 'G', settings=dict(usage_layout='cards', usage_display='remaining', **LAB))
case(
    'cards-color',
    '180x30',
    'Down*2',
    settings=dict(usage_layout='cards', color_theme='colorblind', bar_fill='right', **LAB),
)
case('cards-mono', '124x40', settings=dict(usage_layout='cards', color_theme='monochrome', show_percent=False, **LAB))
case('cards-noreset', '124x40', settings=dict(usage_layout='cards', show_reset=False, **LAB))
case('cards-tiny', '124x14', settings=dict(usage_layout='cards', **LAB))
case('views', '124x30', 'v*3', settings=LAB)
case('view-keys', '124x30', 'a x e d', settings=dict(usage_layout='tiles', **LAB))
case('r', '124x60', 'r')
case('r-wait', '124x60', 'r wait2')
case('r-tabs', '124x60', 'Tab r wait2')
case('r-notice', '124x60', 'd r wait2')
case('r-editing', '124x60', 'r e text:x wait2')
case('r-old', '124x60', 'r wait3', old=True)
case('r-lim1', '124x60', 'r wait2', limited=1)
case('r-lim3', '124x60', 'r wait2', limited=3)
case('r-resets', '124x40', 'Tab Right r wait3', limited=1)
case('r-resets-off', '124x40', 'Tab Right Tab Enter wait1 off r wait2')
case('r-early', '124x60', 'r wait2', first_wait=0.5)

os.makedirs('/results/dashboard', exist_ok=True)
with ThreadPoolExecutor(4) as pool:
    runs = [
        (name, pool.submit(run, i, name, size, keys, **options)) for i, (name, size, keys, options) in enumerate(CASES)
    ]
    for name, result in runs:
        different, same_settings, screens = result.result()
        for which, screen in screens.items():
            with open(f'/results/dashboard/{name}.{which}', 'w') as f:
                f.write(screen)
        if different or not same_settings:
            print(f'--- {name}: {len(different)} different cells, settings {"same" if same_settings else "differ"}')
            print('\n'.join(different[:8]))
        blank = any(len(screen.split()) < 5 for screen in screens.values())
        report(name, len(different) + (not same_settings), blank)
