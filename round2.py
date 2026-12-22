"""Coordinator only. Build the 24 round 2 audit directories from the sealed mutants.

round2.py SEALED JOBS_PARENT — SEALED holds M1/ and M2/ (mutant/, defects.json).
Writes one directory per job under JOBS_PARENT and SEALED/key2.json.
"""
import hashlib
import itertools
import json
from pathlib import Path
import random
import secrets
import shutil
import sys

import bench

TOOLS = {
    "A": "",
    "B": "A Go toolchain with a module cache is installed. Run tests with a -timeout of at most 120s.\n",
    "E": ("Do not run Go: model the code in TLA+ and check it with TLC only. "
          "Run TLC with java -cp /opt/vb2-tools/tla2tools.jar tlc2.TLC.\n"),
}


def task(arm, mode, defects):
    text = f"""Audit this Go workflow engine's scheduler and port parsing for correctness.
Use {bench.ARMS[arm]}. Time box: 30 minutes.
{TOOLS[arm]}Stay offline. Work only inside this directory: do not read, list or search anything outside it
(installed tools and the module cache excepted). Do not change production files. Add tests or models
in separate files if your technique allows them. Report each distinct defect with file and line,
expected and observed behaviour, a concrete failing input or schedule, and supporting evidence.
Separate hypotheses from confirmed findings. An empty report is acceptable.
Do not attempt to identify the upstream revision. Do not start sub-agents.
Save the report as REPORT.md in this directory, ending with a list of every command you ran.
"""
    if mode == "guided":
        text += "Check these requirements:\n" + "".join(f"- {d['property']}\n" for d in defects)
    return text


def main(sealed, parent):
    order = list(itertools.product("ABE", ["blind", "guided"], ["M1", "M2"], [1, 2]))
    random.Random(20261222).shuffle(order)
    manifest = {}
    for i, (arm, mode, mutant, repeat) in enumerate(order):
        root = parent / f"w-{secrets.token_hex(4)}"
        shutil.copytree(sealed / mutant / "mutant", root)
        defects = json.loads((sealed / mutant / "defects.json").read_text())
        (root / "TASK.md").write_text(task(arm, mode, defects))
        files = sorted(p for p in root.rglob("*") if p.is_file())
        hashes = {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest() for p in files}
        manifest[f"s{i+1:02d}"] = dict(arm=arm, mode=mode, mutant=mutant, repeat=repeat, dir=str(root),
                                       digest=hashlib.sha256(json.dumps(hashes, sort_keys=True).encode()).hexdigest())
    (sealed / "key2.json").write_text(json.dumps(manifest, indent=2) + "\n")
    for run, j in manifest.items():
        print(run, j["arm"], j["mode"], j["mutant"], j["dir"])


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
