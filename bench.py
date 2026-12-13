"""Coordinator only. Never expose the coordinator directory to an audit agent."""
import argparse
import csv
import hashlib
import io
import itertools
import json
from pathlib import Path
import random
import subprocess
import tarfile

ARMS = dict(zip("ABCDEFGHIJK", [
    "manual code review only (no execution)", "Go tests, -race and testing/synctest",
    "Staticcheck, golangci-lint and GCatch", "Go fuzzing and Rapid",
    "TLA+ and TLC", "Promela and SPIN", "Gomela", "Gobra",
    "go2lean and Lean 4", "Goose and Perennial", "any available combination"]))
PROPERTIES = {
    "B1": "Without restarts or watchers a job may succeed at most once.",
    "B2": "A stall timer must never overwrite a completed run's final status.",
    "B3": "Disabling the UI must not block progress on status delivery.",
    "B4": "Successful port parsing requires every supplied component to parse as uint16.",
    "B5": "Normal workflow shutdown must let task lifecycle hooks finish."}
# The hooks branch already has scheduler fixes but still contains B4.
CASES = {
    "core": ("26497e74622b562666c5aaca7c3e639fb055e30a", "B1 B2 B3 B4"),
    "core_control": ("83b0044b346e9c17cb3849d9da5343ff2d19c762", ""),
    "hooks": ("1cc089ed0396b9e20bab9fce971145075c70f66b", "B4 B5"),
    "hooks_control": ("97fa6a41484af543c762c531be68156dc3b63a9c", "")}


def snapshot(repo, revision):
    data = subprocess.check_output(["git", "-C", str(repo), "archive", revision,
                                    "LICENSE", "go.mod", "go.sum", "internal"])
    files = {}
    with tarfile.open(fileobj=io.BytesIO(data)) as archive:
        for item in archive:
            name = item.name
            if not item.isfile() or name.endswith("_test.go"):
                continue
            if name not in ("LICENSE", "go.mod", "go.sum", "internal/index.html") and not name.endswith(".go"):
                continue
            raw = archive.extractfile(item).read()
            lines = raw.splitlines(keepends=True)
            files[name] = b"".join(line for line in lines if not (
                (name in ("go.mod", "go.sum") and b"go2lean" in line) or
                (line.lstrip().startswith(b"//") and any(
                    marker in line.lower() for marker in (b"go2lean", b"//lean:", b".tla", b"tla+")))))
    return files


def prompt(arm, mode, case):
    task = f"""Audit this Go workflow engine's scheduler and port parsing for correctness.
Use {ARMS[arm]}. Budget: 30 minutes and 100,000 model input plus output tokens.
Stay offline. Do not change production files. Add tests or models separately if allowed.
Report each distinct defect with file and line, expected and observed behaviour,
a concrete failing input or schedule, and supporting evidence. Separate hypotheses
from confirmed findings. Save your report and artifacts and document omissions.
An empty report is acceptable. Do not attempt to identify the upstream revision.
"""
    if mode == "guided":
        keys = list(PROPERTIES) if case.startswith("hooks") else list(PROPERTIES)[:4]
        task += "Check these requirements:\n" + "".join("- " + PROPERTIES[k] + "\n" for k in keys)
    return task


def prepare(repo, out, repeats, seed, arms):
    if repeats < 1 or not arms or len(set(arms)) != len(arms) or not set(arms) <= ARMS.keys():
        raise ValueError("Use positive repeats and unique arm letters A-K")
    if out.exists():
        raise FileExistsError("Choose a new directory to preserve prior runs")
    snapshots = {key: snapshot(repo, rev) for key, (rev, _) in CASES.items()}
    out.mkdir(parents=True)
    order = list(itertools.product(range(repeats), arms, ["blind", "guided"], CASES))
    random.Random(seed).shuffle(order)
    manifest = {}
    for i, (rep, arm, mode, case) in enumerate(order):
        run = f"r{i+1:04d}"
        root = out / "jobs" / run
        files = dict(snapshots[case], **{"TASK.md": prompt(arm, mode, case).encode()})
        hashes = {}
        for name, content in files.items():
            dest = root / name
            dest.parent.mkdir(exist_ok=True, parents=True)
            dest.write_bytes(content)
            hashes[name] = hashlib.sha256(content).hexdigest()
        manifest[run] = dict(arm=arm, mode=mode, case=case, repeat=rep+1,
                             revision=CASES[case][0], targets=CASES[case][1].split(),
                             digest=hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest())
    (out / "key.json").write_text(json.dumps(dict(seed=seed, jobs=manifest), indent=2))
    with (out / "reviews.csv").open("w", newline="") as f:
        writer = csv.writer(f)
        writer.writerow("run status hits novel false_positives cost_usd seconds human_minutes".split())
        for run in manifest:
            writer.writerow([run, "pending", "", "", "", "", "", ""])
    print(f"{len(manifest)} jobs in {out}/jobs. Isolate each job before handing it to an agent.")


def score(out):
    import math
    jobs = json.loads((out / "key.json").read_text())["jobs"]
    seen, groups = set(), {}
    with (out / "reviews.csv").open() as f:
        for row in csv.DictReader(f):
            run, status = row["run"], row["status"]
            if run in seen or run not in jobs:
                raise ValueError(f"Duplicate or unknown run {run}")
            seen.add(run)
            job = jobs[run]
            group = groups.setdefault((job["arm"], job["mode"]), [0]*10)
            if status == "pending":
                group[0] += 1
                continue
            hits = row["hits"].split()
            targets = job["targets"]
            if status not in ("complete", "timeout", "failed") or len(set(hits)) != len(hits) or not set(hits) <= set(targets):
                raise ValueError(f"Invalid status or hits for {run}")
            novel, fp = int(row["novel"]), int(row["false_positives"])
            cost, elapsed, human = [float(row[k]) for k in ("cost_usd", "seconds", "human_minutes")]
            values = [0, 1, int(status != "complete"), len(hits), len(targets), novel, fp, cost, elapsed, human]
            if any(x < 0 or not math.isfinite(x) for x in values):
                raise ValueError(f"Invalid measurements for {run}")
            for i, x in enumerate(values):
                group[i] += x
    if seen != jobs.keys():
        raise ValueError("Missing reviews. Keep pending rows.")
    def ratio(n, d):
        return f"{n/d:.3f}" if d else "NA"
    print("arm mode pending reviewed interrupted hits targets novel FP recall precision USD USD/detection seconds human_min")
    for (arm, mode), (p, n, fail, h, t, novel, fp, cost, sec, human) in sorted(groups.items()):
        print(arm, mode, p, n, fail, h, t, novel, fp, ratio(h,t), ratio(h+novel,h+novel+fp),
              f"{cost:.2f}", ratio(cost,h+novel), sec, human)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    sub = parser.add_subparsers(dest="command", required=True)
    prep = sub.add_parser("prepare")
    prep.add_argument("repo", type=Path)
    prep.add_argument("out", type=Path)
    prep.add_argument("--repeats", type=int, default=1)
    prep.add_argument("--seed", type=int, default=42)
    prep.add_argument("--arms", default="".join(ARMS))
    sub.add_parser("score").add_argument("out", type=Path)
    args = parser.parse_args()
    if args.command == "prepare":
        prepare(args.repo, args.out, args.repeats, args.seed, args.arms)
    else:
        score(args.out)
