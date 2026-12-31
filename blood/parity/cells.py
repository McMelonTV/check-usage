"""Compares two screens captured with `tmux capture-pane -e`, by character, color and style."""

import re

# Plain text: Go writes the color out, Blood leaves it to the terminal in some places.
PLAIN = (('231', '234', '240'), ('222', '226', '231'))
OFF = {'24': '4', '27': '7', '29': '9'}


def parse(screen):
    rows, style = [], {}
    for line in screen.splitlines():
        row, at = [], 0
        while at < len(line):
            code = re.match(r'\x1b\[([\d;:]*)m', line[at:])
            if code:
                style = apply(style, (code[1] or '0').split(';'))
                at += code.end()
                continue
            look = {k: v for k, v in style.items() if not (k == 'fg' and v in PLAIN)}
            # A space only shows its background.
            row.append((line[at], look if line[at] != ' ' else {k: v for k, v in look.items() if k == 'bg'}))
            at += 1
        rows.append(row)
    return rows


def apply(style, codes):
    style, codes = dict(style), list(codes)
    while codes:
        code = codes.pop(0)
        if code in ('0', ''):
            style = {}
        elif code in ('38', '48'):
            style['fg' if code == '38' else 'bg'] = tuple(codes[1:4])
            del codes[:4]
        elif code in ('39', '49'):
            style.pop('fg' if code == '39' else 'bg', None)
        elif code == '22':
            style.pop('1', None)
            style.pop('2', None)
        elif code in OFF:
            style.pop(OFF[code], None)
        else:
            style[code] = True
    return style


def close(a, b):
    """Rounding may move a color channel by a step or two."""
    if a[0] != b[0] or a[1].keys() != b[1].keys():
        return False
    return all(abs(int(x) - int(y)) <= 2 for k in ('fg', 'bg') for x, y in zip(a[1].get(k, ()), b[1].get(k, ())))


def different(go, blood):
    """Describes every cell that differs."""
    go, blood, found = parse(go), parse(blood), []
    for y in range(max(len(go), len(blood))):
        a = go[y] if y < len(go) else []
        b = blood[y] if y < len(blood) else []
        for x in range(max(len(a), len(b))):
            left = a[x] if x < len(a) else (' ', {})
            right = b[x] if x < len(b) else (' ', {})
            if not close(left, right):
                found.append(f'row {y} column {x}: go {left}, blood {right}')
    return found
