"""Tests for the pre-release checks with recorded stand-ins for the tools."""

from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
STAND_IN = '#!/bin/sh\nprintf "%s\\n" "${0##*/} $*" >>"$CALLS"\n'


class ReleaseChecksTest(unittest.TestCase):
    """The secret scan covers every commit since the previous release."""

    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        base = Path(temporary.name)
        self.repo = base / "repo"
        self.calls = base / "calls"
        tools = base / "bin"
        (self.repo / "scripts").mkdir(parents=True)
        tools.mkdir()
        shutil.copy(ROOT / "scripts/release-checks.sh", self.repo / "scripts")
        shutil.copy(ROOT / "go.mod", self.repo)
        for stand_in in (
            self.repo / "scripts/validate-all",
            self.repo / "scripts/build-targets.sh",
            tools / "go",
            tools / "gitleaks",
        ):
            stand_in.write_text(STAND_IN, encoding="utf-8")
            stand_in.chmod(0o755)
        self.environment = {
            **os.environ,
            "CALLS": str(self.calls),
            "PATH": f"{tools}:{os.environ['PATH']}",
        }
        self._git("init", "-q")
        self._git("config", "user.name", "Release Test")
        self._git("config", "user.email", "release@example.invalid")
        self._git("add", ".")
        self._git("commit", "-qm", "previous release")

    def _git(self, *args: str) -> None:
        subprocess.run(["git", *args], cwd=self.repo, check=True)

    def _tag(self, name: str) -> None:
        self._git("-c", "tag.gpgSign=false", "tag", "-a", name, "-m", name)

    def _run(self) -> subprocess.CompletedProcess[str]:
        return subprocess.run(
            ["scripts/release-checks.sh", "run", "1.0.0-beta.1"],
            cwd=self.repo,
            env=self.environment,
            check=False,
            capture_output=True,
            text=True,
        )

    def test_secret_scan_ignores_specification_tags(self) -> None:
        self._tag("v1.0.0-alpha.9")
        self._git("commit", "--allow-empty", "-qm", "freeze")
        self._tag("spec/example/v1")
        self._git("commit", "--allow-empty", "-qm", "release")
        result = self._run()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn(
            "gitleaks git --redact --log-opts=v1.0.0-alpha.9..HEAD",
            self.calls.read_text(encoding="utf-8").splitlines(),
        )

    def test_missing_release_tag_fails(self) -> None:
        self._tag("spec/example/v1")
        self._git("commit", "--allow-empty", "-qm", "release")
        self.assertNotEqual(self._run().returncode, 0)


if __name__ == "__main__":
    unittest.main()
