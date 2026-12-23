"""Score round 2 from results/round2. Run: python3 round2_score.py"""
import csv
import json
from pathlib import Path

R = Path(__file__).resolve().parent / "results" / "round2"
ARM = {"A": "Code review", "B": "Go tests", "E": "TLA+"}


def load(name):
    return json.loads((R / name).read_text())


key, packets, usage = load("key2.json"), load("packets.json"), load("usage.json")
seconds = {r["run"]: int(r["seconds"]) for r in csv.DictReader((R / "runs.csv").open())}
pairs = [{(p, m["claim"], m["defect"]) for p, v in load(f"verdicts{n}.json").items() for m in v["matches"]}
         for n in (1, 2)]
agreed = pairs[0] & pairs[1]
print(f"Claim matches: reviewer 1 {len(pairs[0])}, reviewer 2 {len(pairs[1])}, both {len(agreed)}\n")
print("| Arm | Mode | Defect hits | Claims marked confirmed | Seconds | New tokens | Cache-read tokens |")
print("|---|---|---:|---:|---:|---:|---:|")
groups, misses = {}, []
for packet, run in packets.items():
    job, u = key[run], usage[run]
    hits = {d for p, _, d in agreed if p == packet}
    g = groups.setdefault((job["arm"], job["mode"]), [0] * 6)
    values = (len(hits), sum(c["status"] == "confirmed" for c in load(f"claims/{packet}.json")),
              seconds[run], u["input"] + u["cache_write"] + u["output"], u["cache_read"], 5)
    groups[job["arm"], job["mode"]] = [a + b for a, b in zip(g, values)]
    misses += [f"{run} ({ARM[job['arm']]}, {job['mode']}): {job['mutant']}-D{i}"
               for i in range(1, 6) if f"{job['mutant']}-D{i}" not in hits]
for (arm, mode), (hit, claims, sec, new, cached, total) in sorted(groups.items()):
    print(f"| {ARM[arm]} | {mode} | {hit} / {total} | {claims} | {sec:,} | {new:,} | {cached:,} |")
print("\nMisses: " + "; ".join(sorted(misses)))
