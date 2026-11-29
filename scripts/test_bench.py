"""Offline command tests: the fake executable makes no provider requests."""

import csv
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("bench.py")
FIELDS = (
    "arm", "run", "success", "requests", "input_tokens", "output_tokens",
    "cache_read_tokens", "cache_creation_tokens", "elapsed_ms", "tool_result_bytes",
)
FAKE_NEO = r'''
import json
import os
from pathlib import Path
import sys

if sys.argv[1:] == ["version"]:
    print("neo version bench-stub")
    sys.exit(0)
assert sys.argv[1:] == ["run", "--json", "--timeout", "10m"]
assert os.environ["NEO_LOG_VERBOSE"] == ""
assert Path("seed").read_bytes() == b"baseline"
Path("seed").write_bytes(b"mutated")
assert Path("neo.yaml").read_text() == os.environ["CONFIG"]
assert os.environ.get("LITERAL", "$HOME ") == "$HOME "
mode = sys.stdin.read().strip()
assert mode != "do not run"
events = [
    {"msg": "tool result", "output": {"bytes": 3}},
    {"msg": "script sub-call", "output": {"bytes": 100}},
    {"msg": "tool result", "output": {"bytes": 5}},
]
if mode != "missing log":
    Path(os.environ["NEO_LOG"]).write_text("".join(json.dumps(e) + "\n" for e in events))
if mode == "no JSON":
    sys.stdout.buffer.write(b"not JSON\r\n")
    sys.stderr.buffer.write(b"raw\xff stderr\n")
    sys.exit(1)
state = Path(os.environ["TEST_COUNTER"])
n = int(state.read_text()) + 1 if state.exists() else 1
state.write_text(str(n))
print(json.dumps({"ok": mode != "expected error", "requests": n, "elapsed_ms": 4,
                  "usage": {"input_tokens": 13, "output_tokens": 7, "cache_read_tokens": 2},
                  "provider": "stub", "model": "fixed", "effort": "low",
                  "final": "ready\n42" if mode != "wrong answer" else "try again"}))
if mode == "expected error":
    sys.exit(3)
'''


class BenchTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.fixture = self.root / "142-probe with space"
        workspace = self.fixture / "workspace"
        workspace.mkdir(parents=True)
        (workspace / "seed").write_bytes(b"baseline")
        (workspace / "neo.yaml").write_text("shared")
        self.output = self.root / "offline-output"
        self.neo = self.root / "fake neo"
        self.neo.write_text(f"#!{sys.executable}\n" + FAKE_NEO)
        self.neo.chmod(0o700)

    def arm(self, name, prompt, rules=None, override=None):
        arm = self.fixture / name
        arm.mkdir()
        (arm / "prompt.md").write_text(prompt)
        if rules is not None:
            (arm / "success.json").write_text(json.dumps(rules))
        (arm / "env").write_text(f"# fixed literal values\n\nCONFIG={override or 'shared'}\nLITERAL=$HOME \n")
        if override is not None:
            (arm / "neo.yaml").write_text(override)

    def run_bench(self, runs=None):
        env = os.environ | {"BENCH_NEO": str(self.neo), "BENCH_TIMEOUT": "10m",
                            "TEST_COUNTER": str(self.root / "counter"), "NEO_LOG_VERBOSE": "1"}
        env.pop("BENCH_RUNS", None)
        if runs is not None:
            env["BENCH_RUNS"] = str(runs)
        return subprocess.run([sys.executable, str(SCRIPT), str(self.fixture), "--output", str(self.output)],
                              capture_output=True, text=True, env=env, timeout=30)

    def test_default_runs_csv_medians_and_fresh_workspace(self):
        self.arm("control", "okay\n", {"output_regex": r"ready\s+42"})
        self.arm("variant", "expected error", {"exit_code": 3}, "arm-config")
        (self.fixture / "notes.md").write_text("Compare only with the stub baseline.")
        process = self.run_bench()
        self.assertEqual(process.returncode, 0, process.stderr)
        with (self.output / "results/runs.csv").open(newline="") as f:
            reader = csv.DictReader(f)
            self.assertEqual(reader.fieldnames, list(FIELDS))
            rows = list(reader)
        self.assertEqual(len(rows), 10)
        self.assertEqual(tuple(rows[0].values()), ("control", "1", "1", "1", "13", "7", "2", "0", "4", "8"))
        self.assertEqual(tuple(rows[-1].values())[:4], ("variant", "5", "1", "10"))
        summary = (self.output / "summary.md").read_text()
        self.assertIn("| control | 5/5 | 3 (1–5) |", summary)
        self.assertIn("| variant | 5/5 | 8 (6–10) |", summary)
        self.assertIn("| 15 (15–15) |", summary)
        self.assertIn("stub / fixed / low", summary)
        self.assertIn("Compare only with the stub baseline.", summary)
        self.assertEqual((self.fixture / "workspace/seed").read_bytes(), b"baseline")
        self.assertEqual((self.fixture / "workspace/neo.yaml").read_text(), "shared")

    def test_failed_runs_keep_exact_output_and_do_not_stop_other_arms(self):
        self.arm("a", "no JSON")
        self.arm("b", "wrong answer", {"output_regex": "ready"})
        self.arm("c", "missing log")
        self.arm("d", "okay")
        process = self.run_bench(1)
        self.assertEqual(process.returncode, 1, process.stderr)
        results = self.output / "results"
        raw, = results.glob("raw-*")
        self.assertEqual((raw / "a/r1/stdout").read_bytes(), b"not JSON\r\n")
        self.assertEqual((raw / "a/r1/stderr").read_bytes(), b"raw\xff stderr\n")
        self.assertEqual((raw / "b/r1/stderr").read_bytes(), b"")
        self.assertFalse((raw / "d").exists())
        with (results / "runs.csv").open(newline="") as f:
            rows = list(csv.DictReader(f))
        self.assertEqual([row["success"] for row in rows], ["0", "0", "0", "1"])
        self.assertEqual((rows[0]["requests"], rows[0]["tool_result_bytes"]), ("", "8"))
        self.assertEqual((rows[2]["requests"], rows[2]["tool_result_bytes"]), ("2", ""))
        summary = (self.output / "summary.md").read_text()
        self.assertIn("b/r1: final answer did not match output_regex", summary)
        self.assertIn("c/r1: invalid or missing Neo tool log", summary)
        self.assertIn("| d | 1/1 | 3 (3–3) |", summary)
        self.assertIn(f"results/{raw.name}/a/r1/stdout", summary)

    def test_rerun_can_write_to_the_fixture_directory(self):
        self.output = self.fixture
        self.arm("control", "okay")
        for _ in range(2):
            process = self.run_bench(1)
            self.assertEqual(process.returncode, 0, process.stderr)

    def test_bad_rules_are_rejected_before_running_any_arm(self):
        self.arm("a", "do not run")
        self.arm("b", "do not run", {"output_regex": "["})
        process = self.run_bench(1)
        self.assertEqual(process.returncode, 2, process.stderr)
        self.assertIn("invalid output_regex", process.stderr)
        self.assertFalse(self.output.exists())


if __name__ == "__main__":
    unittest.main()
