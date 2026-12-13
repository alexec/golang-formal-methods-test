"""Matched comparisons for the frozen 24-job pilot, in USD."""
import argparse
import csv
import json
import math
from pathlib import Path
import bench


def amount(value):
    n = float(value)
    if not math.isfinite(n) or n < 0:
        raise ValueError("Use measured nonnegative costs and times")
    return n


def threshold(delta, gain):
    if gain > 0:
        return f"break-even USD/extra defect {delta/gain:.2f}" if delta > 0 else "more defects at equal or lower cost"
    if gain == 0:
        return "equal yield, compare cost and defect mix"
    return "lower yield at equal or higher cost" if delta >= 0 else f"savings USD/defect forgone {-delta/-gain:.2f}"


def compare(path, rate, reuse):
    if reuse < 1:
        raise ValueError("Reuse must be positive")
    rate = amount(rate)
    bench.score(path)
    jobs = json.loads((path / "key.json").read_text())["jobs"]
    with (path / "reviews.csv").open() as f:
        reviews = {r["run"]: r for r in csv.DictReader(f)}
    with (path / "setup.csv").open() as f:
        setup = {r["arm"]: r for r in csv.DictReader(f)}
    for mode in ("blind", "guided"):
        results = {}
        for arm in "ABE":
            items = [k for k, j in jobs.items() if (j["mode"], j["arm"]) == (mode, arm)]
            if len(items) != 4 or {jobs[k]["case"] for k in items} != set(bench.CASES):
                raise ValueError("Expected the frozen four-case pilot per arm and mode")
            rows = [reviews[k] for k in items]
            s = setup[arm]
            if any(r["status"] == "pending" for r in rows) or not all(s[k].strip() for k in ("setup_usd", "setup_minutes", "source")):
                print(mode, arm, "awaiting reviews or setup measurements")
                continue
            fixed = amount(s["setup_usd"]) + amount(s["setup_minutes"])*rate/60
            variable = sum(amount(r["cost_usd"]) + amount(r["human_minutes"])*rate/60 for r in rows)
            cost = variable + fixed/reuse
            hits = set().union(*(r["hits"].split() for r in rows))
            results[arm] = cost, hits
            unit = f"{cost/len(hits):.2f}" if hits else "NA"
            print(mode, arm, f"USD {cost:.2f}, unique targets {len(hits)}, USD/target {unit}")
        for control in "AB":
            if "E" not in results or control not in results:
                continue
            cost, hits = results["E"]
            baseline, previous = results[control]
            delta = cost - baseline
            print(mode, "E vs", control, f"delta USD {delta:.2f}",
                  "gained", sorted(hits-previous), "lost", sorted(previous-hits),
                  threshold(delta, len(hits)-len(previous)))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--hourly", type=float, required=True, help="loaded human USD/hour")
    parser.add_argument("--reuse", type=int, required=True, help="four-job batches sharing setup")
    opts = parser.parse_args()
    compare(Path("."), opts.hourly, opts.reuse)
