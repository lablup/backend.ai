"""Check `knowledge/check_words.py --staged`. Run it directly: `python scripts/test_check_words.py`.

`/scripts/` is outside the pants source tree, so this cannot be a pants test.
"""

import subprocess
import sys
import tempfile
from pathlib import Path

SCRIPT = Path(__file__).parent / "knowledge" / "check_words.py"
GLOSSARY = "| Do not write | Use |\n|---|---|\n| frobnicate | run |\n"
BAD = "We frobnicate it.\n"
GOOD = "We run it.\n"

# (name, committed text, staged text, working tree text, exit code)
CASES = [
    ("a staged rejected word fails", GOOD, GOOD + BAD, GOOD + BAD, 1),
    ("a staged fixed word passes", GOOD, GOOD + GOOD, GOOD + GOOD, 0),
    ("the index is read, not the fixed working tree", GOOD, GOOD + BAD, GOOD + GOOD, 1),
    ("an unstaged rejected word passes", GOOD, GOOD + GOOD, GOOD + BAD, 0),
    ("a rejected word already committed passes", BAD, BAD + GOOD, BAD + GOOD, 0),
    ("line numbers are those of the index", GOOD, GOOD + BAD, GOOD + GOOD + BAD, 1),
]


def git(root: Path, *args: str) -> None:
    identity = ["-c", "user.name=test", "-c", "user.email=test@example.com"]
    subprocess.run(["git", *identity, *args], cwd=root, check=True, capture_output=True)


def check(root: Path, *args: str) -> subprocess.CompletedProcess[str]:
    return subprocess.run(
        [sys.executable, str(SCRIPT), "--root", str(root), *args],
        capture_output=True,
        text=True,
    )


def run_case(committed: str, staged: str, working: str) -> subprocess.CompletedProcess[str]:
    with tempfile.TemporaryDirectory() as directory:
        root = Path(directory)
        git(root, "init", "-q")
        # The prefixes that a user's configuration changes must not hide the added lines.
        git(root, "config", "diff.mnemonicPrefix", "true")
        (root / "GLOSSARY.md").write_text(GLOSSARY, encoding="utf-8")
        (root / "GLOSSARY.ko.md").write_text("", encoding="utf-8")
        document = root / "doc.md"
        document.write_text(committed, encoding="utf-8")
        git(root, "add", ".")
        git(root, "commit", "-q", "-m", "base")
        document.write_text(staged, encoding="utf-8")
        git(root, "add", "doc.md")
        document.write_text(working, encoding="utf-8")
        return check(root, "--staged")


def main() -> int:
    failures = []
    for name, committed, staged, working, expected in CASES:
        result = run_case(committed, staged, working)
        if result.returncode != expected:
            failures.append(f"{name}: exit {result.returncode}\n{result.stdout}{result.stderr}")
    with tempfile.TemporaryDirectory() as directory:
        result = check(Path(directory), "--staged", "--base", "main")
        if result.returncode != 2:
            failures.append(f"--staged with --base is a usage error: exit {result.returncode}")
    for failure in failures:
        print(failure)
    print(f"{len(CASES) + 1 - len(failures)}/{len(CASES) + 1} cases passed")
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
