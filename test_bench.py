import contextlib
import csv
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import bench


class Pilot(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.out = Path(tmp.name) / "pilot"
        with patch("bench.snapshot", return_value={"go.mod": b"module example.org/test"}):
            with contextlib.redirect_stdout(io.StringIO()):
                bench.prepare(".", self.out, 1, 42, "A")
        self.jobs = json.loads((self.out / "key.json").read_text())["jobs"]
        self.csv = self.out / "reviews.csv"

    def test_isolation(self):
        self.assertEqual(len(self.jobs), 8)
        for run, meta in self.jobs.items():
            path = self.out / "jobs" / run
            self.assertEqual(set(p.name for p in path.iterdir()), {"TASK.md", "go.mod"})
            prompt = (path / "TASK.md").read_text()
            self.assertNotIn(meta["revision"], prompt)
            self.assertEqual(bench.PROPERTIES["B4"] in prompt, meta["mode"] == "guided")
            self.assertEqual(bench.PROPERTIES["B5"] in prompt,
                             meta["mode"] == "guided" and meta["case"].startswith("hooks"))

    def test_no_overwrite(self):
        with self.assertRaises(FileExistsError):
            bench.prepare(".", self.out, 1, 42, "A")

    def fill(self, wrong=False):
        with self.csv.open() as f:
            header = next(csv.reader(f))
        with self.csv.open("w", newline="") as f:
            writer = csv.writer(f)
            writer.writerow(header)
            for run, job in self.jobs.items():
                core = job["case"] == "core"
                writer.writerow([run, "complete" if core else "failed",
                                 "B1 B4" if core or wrong else "", 0, int(core), 1, 10, 0])

    def test_failed_runs_count(self):
        self.fill()
        result = io.StringIO()
        with contextlib.redirect_stdout(result):
            bench.score(self.out)
        self.assertIn("A blind 0 4 3 2 6 0 1 0.333 0.667 4.00 2.000", result.getvalue())

    def test_impossible_hit(self):
        self.fill(True)
        with self.assertRaises(ValueError):
            bench.score(self.out)

    def test_missing_reviews(self):
        self.csv.write_text("run,status\n")
        with self.assertRaises(ValueError):
            bench.score(self.out)

class Economics(unittest.TestCase):
    def test_dedup_and_amortization(self):
        import economics
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            with patch("bench.snapshot", return_value={}), contextlib.redirect_stdout(io.StringIO()):
                bench.prepare("", root / "batch", 1, 42, "ABE")
            root = root / "batch"
            (root / "setup.csv").write_text("arm,setup_usd,setup_minutes,source\nA,0,0,test\nB,0,0,test\nE,10,10,test\n")
            jobs = json.loads((root / "key.json").read_text())["jobs"]
            with (root / "reviews.csv").open("w", newline="") as f:
                w = csv.writer(f)
                w.writerow("run status hits novel false_positives cost_usd seconds human_minutes".split())
                for k,j in jobs.items():
                    hits = [b for b in j["targets"] if b == "B4" or (b == "B1" and j["arm"] == "E")]
                    w.writerow([k,"complete"," ".join(hits),0,0,1,5,1])
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                economics.compare(root, 60, 2)
            self.assertIn("blind E USD 18.00, unique targets 2", out.getvalue())
            self.assertIn("break-even USD/extra defect 10.00", out.getvalue())
            self.assertIn("equal yield", economics.threshold(0, 0))
