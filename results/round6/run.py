"""run.py SUITE_DIR OUT.json [--jobs N] [--timeout S] [ID...] — run a frozen check suite on each change.

A change is 'clean', a planted defect C.. or a benign change N.. (from /home/user/r6/benign).
Exit 0 = pass, 1 = a check failed, anything else = could not run.
"""
import json, os, shutil, subprocess, sys, tempfile, time, signal
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
REPO = '/home/user/golang-formal-methods-test'
def git(p): return subprocess.check_output(['git', '-C', REPO, 'show', 'HEAD:' + p])
def patch_for(c):
    if c == 'clean': return b''
    if c.startswith('N'): return Path(f'/home/user/r6/benign/{c}.patch').read_bytes()
    return git(f'results/round3/candidates/patches/{c}.patch')
def one(suite, c, limit):
    d = Path(tempfile.mkdtemp(prefix='chg-'))
    try:
        shutil.copytree('/home/user/r5/base', d, dirs_exist_ok=True)
        if c != 'clean':
            subprocess.run(['patch', '-p1', '-F0', '--no-backup-if-mismatch'], input=patch_for(c), cwd=d, check=True, capture_output=True)
        shutil.copytree(suite, d, dirs_exist_ok=True)
        t = time.time()
        p = subprocess.Popen(['./check.sh'], cwd=d, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
        try:
            out, _ = p.communicate(timeout=limit); rc = p.returncode
        except subprocess.TimeoutExpired:
            os.killpg(p.pid, signal.SIGKILL); out, _ = p.communicate(); rc = 124
        finally:
            try: os.killpg(p.pid, signal.SIGKILL)
            except ProcessLookupError: pass
        text = out.decode(errors='replace').replace(str(d), '.')
        return c, dict(rc=rc, seconds=round(time.time() - t, 1), tail=text[-3000:])
    finally:
        shutil.rmtree(d, ignore_errors=True)
def main():
    a = sys.argv[1:]; suite, outp = a[0], a[1]; a = a[2:]; jobs, limit = 3, 180
    while a and a[0].startswith('--'):
        if a[0] == '--jobs': jobs = int(a[1])
        else: limit = int(a[1])
        a = a[2:]
    ids = a or ['clean'] + sorted(x['id'] for x in json.loads(git('results/round3/candidates/candidates.json')) if x['id'] not in ('C20', 'C33')) + sorted(p.stem for p in Path('/home/user/r6/benign').glob('N*.patch'))
    out = Path(outp); res = json.loads(out.read_text()) if out.exists() else {}
    with ThreadPoolExecutor(jobs) as ex:
        for c, r in ex.map(lambda c: one(suite, c, limit), ids):
            res[c] = r; out.write_text(json.dumps(res, indent=1))
    for c in ids: print(c, res[c]['rc'], res[c]['seconds'], end='; ')
    print()
if __name__ == '__main__': main()
