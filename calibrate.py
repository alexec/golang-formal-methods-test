"""Offline coordinator check against the actual Port.Unstring implementation."""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import bench

TEST = '''package types

import "testing"

func TestBadPort(t *testing.T) {
    for _, input := range []string{":8080", "70000:80"} {
        var p Port
        if p.Unstring(input) == nil {
            t.Errorf("accepted invalid port %s", input)
        }
    }
}
'''

for case, (revision, expected) in bench.CASES.items():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        files = bench.snapshot(sys.argv[1], revision)
        for name, content in files.items():
            dest = root / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(content)
        env = dict(os.environ, GOPROXY="off", GOWORK="off")
        subprocess.run(["go", "build", "./internal/..."], cwd=root, env=env, check=True)
        (root / "internal/types/calibration_test.go").write_text(TEST)
        run = subprocess.run(["go", "test", "-count=1", "./internal/types"], cwd=root,
                             env=env, capture_output=True, text=True)
        broken = "B4" in expected.split()
        if run.returncode != int(broken) or run.stdout.count("accepted invalid port") != 2*int(broken):
            sys.exit(case + " unexpected result\n" + run.stdout + run.stderr)
        print(case, "reproduced B4" if broken else "rejected both invalid inputs")
