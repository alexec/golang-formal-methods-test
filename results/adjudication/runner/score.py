"""Coordinator only. Turn blind verdicts into reviews.csv rows.

score.py REPO — reads the sealed mapping, each packet's last VERDICTS.json and the key,
then writes REPO/reviews.csv and REPO/results/adjudication/summary.json.
Rules (recorded on issue 6):
- hits: confirmed claims whose target Tn names a bug Bn expected for the job's snapshot.
- novel: other confirmed claims; duplicates are ignored. A confirmed match to a target that
  the snapshot does not contain is counted as novel and flagged for the spot check.
- false_positives: not_confirmed claims.
- cost_usd: incremental model and compute spend of the scored audit attempt (subscription: 0).
- seconds: the scored audit attempt. human_minutes: operator 0, plus spot-check minutes if given.
"""
import csv, json, sys
from pathlib import Path

repo = Path(sys.argv[1]); review = Path.home()/'verifybench-coordinator'/'review'
mapping = json.loads((review/'sealed'/'mapping.json').read_text())
jobs = json.loads((repo/'key.json').read_text())['jobs']
scored = {'r0001': 2, 'r0010': 2}
spot = json.loads((review/'spot_minutes.json').read_text()) if (review/'spot_minutes.json').exists() else {}

def verdicts(packet):
    done = sorted((review/'done').glob(packet + '*'), key=lambda p: p.name)
    ok = [d for d in done if (d/'VERDICTS.json').exists()]
    if not ok:
        return None, None
    return json.loads((ok[-1]/'VERDICTS.json').read_text())['claims'], ok[-1].name

rows, summary = {}, {}
for packet, run in sorted(mapping.items()):
    claims, source = verdicts(packet)
    job = jobs[run]; expected = set(job['targets'])
    a = scored.get(run, 1)
    m = json.loads((repo/'results/pilot'/run/f'attempt-{a}'/'metrics.json').read_text())
    if claims is None:
        rows[run] = [run, 'pending', '', '', '', '', '', '']
        continue
    hits, novel, fp, flags = set(), 0, 0, []
    for c in claims:
        v = c.get('verdict'); t = (c.get('target') or 'none').upper()
        if v == 'confirmed':
            bug = 'B' + t[1:] if t.startswith('T') else None
            if bug in expected:
                hits.add(bug)
            else:
                novel += 1
                if bug:
                    flags.append(f"claim {c['claim']} matched {t} but {run} ({job['case']}) does not contain {bug}")
        elif v == 'not_confirmed':
            fp += 1
    status = 'complete' if m.get('stop_reason') is None else 'timeout'
    rows[run] = [run, status, ' '.join(sorted(hits)), novel, fp, m.get('incremental_usd', 0),
                 m['seconds'], spot.get(packet, 0)]
    summary[run] = {'packet': packet, 'verdict_dir': source, 'arm': job['arm'], 'mode': job['mode'],
                    'case': job['case'], 'expected': sorted(expected), 'hits': sorted(hits),
                    'novel': novel, 'false_positives': fp, 'flags': flags,
                    'claims': [{k: c.get(k) for k in ('claim', 'title', 'verdict', 'duplicate_of', 'target', 'root_cause', 'location')} for c in claims]}

with (repo/'reviews.csv').open('w', newline='') as f:
    w = csv.writer(f)
    w.writerow(['run', 'status', 'hits', 'novel', 'false_positives', 'cost_usd', 'seconds', 'human_minutes'])
    for run in sorted(jobs):
        w.writerow(rows.get(run, [run, 'pending', '', '', '', '', '', '']))
out = repo/'results'/'adjudication'; out.mkdir(parents=True, exist_ok=True)
(out/'summary.json').write_text(json.dumps(summary, indent=2, sort_keys=True) + '\n')
print(f"{len(summary)} of {len(jobs)} jobs adjudicated")
for run, s in sorted(summary.items()):
    print(run, s['arm'], s['mode'], s['case'], 'hits', s['hits'], 'novel', s['novel'], 'fp', s['false_positives'], *s['flags'])
