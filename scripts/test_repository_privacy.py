"""Exercise the privacy guard in an isolated synthetic Git repository."""

from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


GUARD = Path(__file__).with_name("check_repository_privacy.py").resolve()


class PrivacyHistoryTests(unittest.TestCase):
    def test_recovery_refs_are_preserved_and_publishable_ancestry_is_checked(self):
        with tempfile.TemporaryDirectory(prefix="ncade-privacy-", ignore_cleanup_errors=True) as temporary:
            root = Path(temporary)
            hooks = root / "empty-hooks"
            hooks.mkdir()

            def git(*args):
                result = subprocess.run(
                    ["git", "-c", "user.name=Privacy Test", "-c", "user.email=privacy@example.invalid",
                     "-c", "commit.gpgsign=false", "-c", f"core.hooksPath={hooks}", *args],
                    cwd=root, capture_output=True, text=True, check=True,
                )
                return result.stdout.strip()

            def check(expected, strict=False):
                refs_before = git("show-ref")
                command = [sys.executable, "-IB", str(GUARD)]
                if strict:
                    command.append("--include-local-recovery-refs")
                result = subprocess.run(command, cwd=root, capture_output=True, text=True)
                self.assertEqual(expected, result.returncode, result.stdout + result.stderr)
                self.assertEqual(refs_before, git("show-ref"), "Guard must not change recovery or published refs")

            git("init", "--initial-branch=main", "--template=")
            (root / "README.md").write_text("Synthetic public fixture.\n")
            git("add", "README.md")
            git("commit", "-m", "Synthetic public baseline")
            check(0)
            private = root / "scripts/Manage-CatalogApi.ps1"
            private.parent.mkdir()
            private.write_text("# Synthetic path fixture; no administration code or credentials.\n")
            git("add", "scripts/Manage-CatalogApi.ps1")
            check(1)  # The index is always checked, even before a commit.
            git("stash", "push", "-m", "Synthetic local recovery")
            recovery = git("rev-parse", "refs/stash")
            git("update-ref", "refs/codex/turn-diffs/synthetic", recovery)
            check(0)
            check(1, strict=True)
            # A private path in a commit reachable only through another branch,
            # tag or remote must still fail the default check. Main stays clean.
            for ref in ("refs/heads/historical", "refs/tags/historical", "refs/remotes/origin/historical"):
                with self.subTest(ref=ref):
                    git("update-ref", ref, recovery)
                    check(1)
                    git("update-ref", "-d", ref)
                    check(0)
            check(1, strict=True)


if __name__ == "__main__":
    unittest.main()
