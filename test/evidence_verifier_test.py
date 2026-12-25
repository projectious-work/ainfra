"""Verify evidence exports without ainfra.

`verify` is a complete recipient of the draft evidence-export@v1. It shares no
code with ainfra. The test compares its decisions with every case of the
specification.
"""

import json
import tomllib
import unittest
from datetime import UTC, datetime, timedelta
from pathlib import Path

from handover_verifier_test import read_policy, trusted_signers
from jsonschema import Draft202012Validator

SPEC = (Path(__file__).resolve().parents[1]
        / "docs/specs/evidence-export/v1")
NOW = datetime(2026, 12, 25, 12, tzinfo=UTC)
SCHEMA = Draft202012Validator(json.loads(
    (SPEC / "schemas/operational-evidence.schema.json").read_text()))


def verify(directory, policy, now):
    """Return the trust and its signers, or the diagnostic code."""
    contents = (directory / "evidence.json").read_bytes()
    statement = json.loads(contents)
    if "capabilities" in policy or not SCHEMA.is_valid(statement):
        return "AINFRA-E7110"
    predicate = statement["predicate"]
    subjects = [
        {"name": f"runs/{run['id']}/evidence.sha256",
         "digest": {"sha256": run["evidence"]["digest"][len("sha256:"):]}}
        for run in predicate["runs"]]
    if statement["subject"] != subjects:
        return "AINFRA-E7110"

    names = trusted_signers(directory, policy, contents, now,
                            "evidence.dsse.json")
    if names is None and policy.get("unsigned") != "allow":
        return "AINFRA-E7111"
    if names is not None and len(names) < policy["threshold"]:
        return "AINFRA-E7111"
    if predicate["deployment"] not in policy["deployments"]:
        return "AINFRA-E7113"
    amount, unit = policy["maximumAge"][:-1], policy["maximumAge"][-1]
    maximum = timedelta(**{{"h": "hours", "m": "minutes"}[unit]: int(amount)})
    age = now - datetime.fromisoformat(predicate["exportedAt"])
    if age > maximum or age < timedelta(minutes=-5):
        return "AINFRA-E7112"
    return ("unsigned" if names is None else "signed", names or [])


class EvidenceVerifierTest(unittest.TestCase):
    def test_cases_of_the_specification(self):
        cases = tomllib.loads((SPEC / "interfaces.toml").read_text())["case"]
        self.assertEqual(len(cases), 12)
        for case in cases:
            with self.subTest(case):
                directory = (SPEC / "examples/export"
                             if case["export"] == "examples"
                             else SPEC / "fixtures/export" / case["export"])
                policy = read_policy(SPEC / "fixtures/policies"
                                     / f"{case['policy']}.yaml")
                expected = case["expect"]
                if not expected.startswith("AINFRA-"):
                    expected = (expected, case.get("signers", []))
                self.assertEqual(verify(directory, policy, NOW), expected)


if __name__ == "__main__":
    unittest.main()
