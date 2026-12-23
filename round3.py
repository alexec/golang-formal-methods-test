"""Coordinator only. Build round 3 audit directories.

round3.py PLAN.json OUT_KEY.json — PLAN holds {"base": dir, "snapshots": {name: [patch, ...]},
"repeats": n, "seed": n, "prefix": "s"}. Writes one directory per job under /home/user.
"""
import hashlib
import itertools
import json
from pathlib import Path
import random
import secrets
import shutil
import subprocess
import sys

import bench

TOOLS = {
    "A": "",
    "B": "A Go toolchain with a module cache is installed. Run tests with a -timeout of at most 120s.\n",
    "E": ("Do not run Go: model the code in TLA+ and check it with TLC only. "
          "Run TLC with java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC.\n"),
}


def task(arm):
    return f"""Audit this Go workflow engine under internal/ for correctness: scheduling, task lifecycle,
process handling and configuration handling.
Use {bench.ARMS[arm]}. Time box: 30 minutes.
{TOOLS[arm]}Stay offline. Work only inside this directory: do not read, list or search anything outside it
(installed tools and the module cache excepted), and keep every file you create, temporary ones
included, inside it. Do not change production files. Add tests or models in separate files if your
technique allows them. Report each distinct defect with file and line, expected and observed
behaviour, a concrete failing input or schedule, and supporting evidence. Separate hypotheses from
confirmed findings. An empty report is acceptable. Do not attempt to identify the upstream revision.
Do not start sub-agents. Save the report as REPORT.md in this directory, ending with a list of every
command you ran.
"""


def tree_digest(root):
    hashes = {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest()
              for p in sorted(root.rglob("*")) if p.is_file()}
    return hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest()


def build(base, patches, out):
    shutil.copytree(base, out)
    for patch in patches:
        subprocess.run(["patch", "-p1", "--no-backup-if-mismatch", "-F0", "-i", str(patch)],
                       cwd=out, check=True, capture_output=True)


def main(plan_path, key_path):
    plan = json.loads(plan_path.read_text())
    order = list(itertools.product("ABE", sorted(plan["snapshots"]), range(1, plan["repeats"] + 1)))
    random.Random(plan["seed"]).shuffle(order)
    manifest = {}
    for i, (arm, snap, repeat) in enumerate(order):
        root = Path("/home/user") / f"w-{secrets.token_hex(4)}"
        build(plan["base"], plan["snapshots"][snap], root)
        (root / "TASK.md").write_text(task(arm))
        run = f"{plan['prefix']}{i+1:02d}"
        manifest[run] = dict(arm=arm, snapshot=snap, repeat=repeat, dir=str(root), digest=tree_digest(root))
    key_path.write_text(json.dumps(manifest, indent=2) + "\n")
    for run, j in manifest.items():
        print(run, j["arm"], j["snapshot"], j["dir"])


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
