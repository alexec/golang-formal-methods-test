"""Rerun every non-zero result (and clean) of each suite twice more, one at a time."""
import json, subprocess, sys
from pathlib import Path
R = Path('/home/user/r6')
done = (R / 'out/confirm.log').read_text() if (R / 'out/confirm.log').exists() else ''
for s, out in [(a, a) for a in ['I3', 'I2', 'B', 'D', 'E', 'F', 'H', 'I', 'J']] + [('upstream', 'upstream')]:
    first = json.loads((R / f'out/{out}.json').read_text())
    ids = ['clean'] + [k for k, v in first.items() if v['rc'] and k != 'clean']
    for n in (2, 3):
        if f'{s} {n} done' in done: continue
        subprocess.run(['python3', '-I', 'run.py', f'suites/{s}', f'out/{s}-r{n}.json', '--jobs', '1', '--timeout', '320', *ids], cwd=R, stdout=(R / f'out/{s}-r{n}.log').open('w'))
        print(s, n, 'done', flush=True)
