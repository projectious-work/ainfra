"""Tests for the licence policy of scripts/validate-licences."""

from __future__ import annotations

import importlib.util
import unittest
from importlib.machinery import SourceFileLoader
from pathlib import Path

SCRIPT = Path(__file__).resolve().parents[1] / "scripts/validate-licences"
LOADER = SourceFileLoader("validate_licences", str(SCRIPT))
SPEC = importlib.util.spec_from_loader(LOADER.name, LOADER)
licences = importlib.util.module_from_spec(SPEC)
LOADER.exec_module(licences)

POLICY = {
    "permissive": ["MIT", "Apache-2.0"],
    "weak_copyleft": ["MPL-2.0"],
    "restricted": ["GPL-3.0-only"],
}


class LicenceCheckTest(unittest.TestCase):
    """Exercise the policy decision without scanning dependencies."""

    def judge(self, *found: str, review: dict | None = None) -> str | None:
        """Judge a set of licences against the test policy."""
        return licences.judge(set(found), review, POLICY)

    def test_permissive_choice_passes(self) -> None:
        """One permissive option of an OR expression is enough."""
        self.assertIsNone(self.judge("GPL-3.0-only OR MIT"))

    def test_every_separate_licence_counts(self) -> None:
        """A permissive licence does not hide a second, restricted one."""
        self.assertIn("SSC-010", self.judge("MIT", "GPL-3.0-only"))

    def test_weak_copyleft_needs_review(self) -> None:
        """A review clears weak copyleft."""
        self.assertIn("SSC-009", self.judge("MPL-2.0"))
        self.assertIsNone(self.judge("MPL-2.0", review={"reason": "x"}))

    def test_restricted_needs_a_person(self) -> None:
        """A review without an approver does not clear a restricted licence."""
        review = {"reason": "x"}
        self.assertIn("SSC-010", self.judge("GPL-3.0-only", review=review))
        review["approved_by"] = "Owner, 2026-01-01"
        self.assertIsNone(self.judge("GPL-3.0-only", review=review))

    def test_unknown_and_missing_fail(self) -> None:
        """An unclassified or unreadable licence blocks the change."""
        self.assertIn("SSC-011", self.judge("Proprietary"))
        self.assertIn("SSC-011", self.judge())

    def test_licence_texts(self) -> None:
        """Texts are recognised across line breaks."""
        text = "GNU GENERAL PUBLIC LICENSE\n    Version 3, 29 June 2007"
        self.assertEqual(licences.identify(text), "GPL-3.0-only")
        self.assertIsNone(licences.identify("All rights reserved."))


if __name__ == "__main__":
    unittest.main()
