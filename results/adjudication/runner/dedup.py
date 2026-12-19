"""Cluster confirmed non-target claims into distinct root causes (rules by location and wording)."""
import json, re, sys
from pathlib import Path
S = json.loads(Path(sys.argv[1]).read_text())
RULES = [
 ('N1', 'Numeric JSON port is narrowed to uint16 without a range check', r'ports\.go.*(narrow|wrap|uint16|range|truncat|overflow|outside|65535)|(narrow|wrap|truncat|outside uint16|out-of-range|above 65535).*(numeric|scalar)|(numeric|scalar).*(narrow|wrap|truncat|outside|out-of-range|overflow)'),
 ('N2', 'Ports.UnmarshalJSON appends to an existing value instead of replacing it', r'append|reus|stale|accumulat|re-decod|retains'),
 ('N3', 'JSON null for ports becomes a zero-valued port', r'null'),
 ('N4', 'Numeric ports inside a JSON array are rejected', r'array are rejected|inside a json array'),
 ('N5', 'Probe URL port parsing discards parse errors (invalid or missing port becomes 0)', r'probe\.go|probe (url|uri)? ?port|generic probe|url/probe|invalid probe port|probe port'),
 ('N6', 'HTTP action URL port parsing discards parse errors', r'http_get_action|http (action|probe)|url-based'),
 ('N7', 'Status output shows a default host port as 0', r'host port|port zero in the scheduler|displayed as port|printed as|prints zero'),
 ('N8', 'A service with no ports skips its readiness probe and releases dependents', r'(no ports|without ports).*(readiness|releases)|readiness.*(no ports|without ports)|readiness probe but no ports'),
 ('N9', 'A service with an explicitly empty port list blocks dependents', r'empty port'),
 ('N10', 'A probe or readiness failure is overwritten as cancellation', r'(probe|readiness) failure'),
 ('N11', 'A skipped task with restartPolicy Always prevents scheduler exit', r'restartpolicy always'),
 ('N12', 'A lowercase job type does not block dependents while running', r'lowercase job type'),
 ('N13', 'Readiness then successful exit of a service parent dispatches a child twice', r'readiness plus|reports ready|service parent|parent exit'),
 ('N1b', 'Two-component port string skips validation of one component', r'two-component'),
]
out = {}; unassigned = []
for run, s in sorted(S.items()):
    for c in s['claims']:
        if c['verdict'] != 'confirmed': continue
        t = (c.get('target') or 'none').upper(); bug = 'B' + t[1:] if t.startswith('T') else None
        if bug in s['hits']: continue
        text = f"{c['title']} {c.get('location') or ''}".lower()
        ids = [i for i, _, rx in RULES if re.search(rx, text)]
        # Prefer specific rules: drop N1 when a more specific port rule matched.
        if len(ids) > 1 and 'N1' in ids and any(i in ids for i in ('N2', 'N3', 'N4', 'N1b')): ids.remove('N1')
        if len(ids) > 1 and 'N5' in ids and 'N7' in ids: ids.remove('N5')
        if not ids: unassigned.append((run, s['packet'], c['title'], c.get('location'))); continue
        for i in ids: out.setdefault(i, set()).add(run)
names = {i: n for i, n, _ in RULES}
for i in sorted(out, key=lambda x: (len(x), x)): print(i, len(out[i]), names[i], sorted(out[i]))
print('UNASSIGNED', *unassigned, sep='\n  ')
json.dump({i: {'name': names[i], 'runs': sorted(r)} for i, r in out.items()}, open(sys.argv[2], 'w'), indent=2, sort_keys=True)
