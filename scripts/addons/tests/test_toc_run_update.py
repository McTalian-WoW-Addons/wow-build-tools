import json
import os
import subprocess  # trunk-ignore(bandit/B404)
import tempfile
import unittest

SCRIPT = os.path.join(
    os.path.dirname(__file__), "..", "..", "..", "toc", "update", "run-update.sh"
)

# Records its argv and reports one added version, two if run for "B".
FAKE = """#!/usr/bin/env bash
echo "$*" >>"$CALLS"
echo "log line" >&2
case "$*" in
*"-a Bad"*) exit 1 ;;
*"-a B "*) echo '{"total_added": 2, "total_removed": 1}' ;;
*) echo '{"total_added": 1, "total_removed": 0}' ;;
esac
"""


class RunUpdateTests(unittest.TestCase):
    def run_script(self, dirs, args=" -b -p"):
        with tempfile.TemporaryDirectory() as tmp:
            fake, calls, output = (f"{tmp}/{n}" for n in ("wbt", "calls", "out"))
            with open(fake, "w") as f:
                f.write(FAKE)
            os.chmod(fake, 0o700)
            env = {
                **os.environ,
                "WBT_BIN": fake,
                "CALLS": calls,
                "GITHUB_OUTPUT": output,
                "ADDON_DIRS": dirs,
                "UPDATE_ARGS": args,
            }
            # trunk-ignore(bandit/B603)
            proc = subprocess.run([SCRIPT], env=env, capture_output=True, text=True)
            if proc.returncode:
                return proc, None, None
            with open(calls) as f:
                argv = f.read().splitlines()
            with open(output) as f:
                lines = f.read().splitlines()
            return proc, argv, "\n".join(lines[1:-1])

    def test_single_dir_passes_through(self):
        _, argv, out = self.run_script("A")
        self.assertEqual(argv, ["toc update -a A -b -p --json --no-splash"])
        self.assertEqual(out, '{"total_added": 1, "total_removed": 0}')

    def test_default_dir_omits_flag(self):
        _, argv, _ = self.run_script(".", "")
        self.assertEqual(argv, ["toc update --json --no-splash"])

    def test_blank_dirs_and_args(self):
        proc, argv, _ = self.run_script("\n  \n", "")
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(argv, ["toc update --json --no-splash"])

    def test_stays_bash_3_2_compatible(self):
        # bash 5 accepts both of these, so running the script can't catch them.
        with open(SCRIPT) as f:
            code = "\n".join(line for line in f if not line.lstrip().startswith("#"))
        self.assertNotRegex(code, r"\b(mapfile|readarray)\b")
        for name in ("ARGS", "DIR_ARGS"):
            expansion = f'"${{{name}[@]}}"'
            guarded = f"${{{name}[@]+{expansion}}}"
            self.assertIn(guarded, code)
            self.assertNotIn(expansion, code.replace(guarded, ""))

    def test_several_dirs_summed(self):
        _, argv, out = self.run_script("A\nB\n")
        self.assertEqual(len(argv), 2)
        result = json.loads(out)
        self.assertEqual((result["total_added"], result["total_removed"]), (3, 1))
        self.assertEqual(list(result["addons"]), ["A", "B"])

    def test_failure_names_dir(self):
        proc, _, _ = self.run_script("A\nBad")
        self.assertEqual(proc.returncode, 1)
        self.assertIn("'Bad'", proc.stdout)


if __name__ == "__main__":
    unittest.main()
