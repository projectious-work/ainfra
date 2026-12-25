"""Verify evidence exports without ainfra.

`verify` is a complete recipient of the draft evidence-export@v1. It shares no
code with ainfra. The test compares its decisions with every case of the
specification.
"""

import base64
import json
import re
import tomllib
import unittest
from datetime import UTC, datetime, timedelta
from pathlib import Path

import yaml
from handover_verifier_test import read_policy, trusted_signers
from jsonschema import Draft202012Validator

SPEC = (Path(__file__).resolve().parents[1]
        / "docs/specs/evidence-export/v1")
NOW = datetime(2026, 12, 25, 12, tzinfo=UTC)
FILES = {"evidence.json", "evidence.dsse.json"}
LIMIT = 16 * 1024 * 1024


def validator(name):
    """The validator for one schema of the specification."""
    return Draft202012Validator(json.loads(
        (SPEC / f"schemas/{name}.schema.json").read_text()))


STATEMENT = validator("operational-evidence")
ENVELOPE = validator("provenance-envelope")
POLICY = validator("target-policy")


UNSAFE = re.compile("[\x00-\x1f\x7f-\x9f\u2028\u2029\u202a-\u202e"
                    "\u2066-\u2069\ufffd\ud800-\udfff]")


def canonical(text):
    """Whether a text is Base64 in its only canonical form."""
    try:
        return base64.b64encode(
            base64.b64decode(text, validate=True)).decode() == text
    except ValueError:
        return False


def closed(pairs):
    """Refuse an object with a duplicate member (EVX-053, rule 1)."""
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError("duplicate member")
    return result


def whole(text):
    """Refuse a fraction or an exponent (EVX-053, rule 2)."""
    raise ValueError(f"unsupported number {text}")


def read(path):
    """Decode one document strictly."""
    text = path.read_bytes().decode("utf-8")
    return json.loads(text, object_pairs_hook=closed, parse_float=whole,
                      parse_constant=whole)


def texts(value):
    """Every text of a document."""
    if isinstance(value, str):
        yield value
    elif isinstance(value, list | dict):
        for item in value if isinstance(value, list) else value.values():
            yield from texts(item)


def outcome(stages):
    """The outcome that EVX-024 derives from the stages."""
    states = {stage["operation"]: stage["state"] for stage in stages}.values()
    if not states:
        return "planned"
    if set(states) & {"started", "cancelled", "inspection-required"}:
        return "unknown"
    return "failed" if "failed" in states else "succeeded"


def consistent(statement):
    """Check the rules 3 to 8 of EVX-053."""
    predicate = statement["predicate"]
    runs = predicate["runs"]
    for run in runs:
        for item in [run, *run["approvals"], *run["stages"]]:
            for name, value in item.items():
                if name.endswith("At"):
                    datetime.fromisoformat(value)
    datetime.fromisoformat(predicate["exportedAt"])
    described = [run["id"] for run in runs]
    unreadable = [run["id"] for run in predicate["unreadableRuns"]]
    subjects = [
        {"name": f"runs/{run['id']}/evidence.sha256",
         "digest": {"sha256": run["evidence"]["digest"][len("sha256:"):]}}
        for run in runs]
    return (not any(UNSAFE.search(text) for text in texts(statement))
            and described == sorted(described)
            and unreadable == sorted(unreadable)
            and len({*described, *unreadable})
            == len(described) + len(unreadable)
            and not (predicate["selection"] == "selected" and unreadable)
            and statement["subject"] == subjects
            and all(run["outcome"] == outcome(run["stages"]) for run in runs))


def valid_policy(path, policy):
    """Check EVX-051 and the content rules of EVX-055."""
    signers = policy.get("signers", [])
    return (POLICY.is_valid(yaml.safe_load(
                path.read_text().replace("Z\n", "Z'\n")
                .replace("notBefore: ", "notBefore: '")
                .replace("notAfter: ", "notAfter: '")))
            and "capabilities" not in policy
            and len({signer["name"] for signer in signers}) == len(signers)
            and len({signer["publicKey"] for signer in signers})
            == len(signers)
            and (not signers or policy["threshold"] <= len(signers))
            and all(signer.get("notBefore", "") < signer["notAfter"]
                    for signer in signers if "notAfter" in signer))


def valid_export(directory):
    """Check the files of an export (EVX-052, checks 2 and 3)."""
    entries = list(directory.iterdir())
    if ("evidence.json" not in {entry.name for entry in entries}
            or any(entry.name not in FILES or entry.is_symlink()
                   or not entry.is_file() or entry.stat().st_size > LIMIT
                   for entry in entries)):
        return False
    try:
        statement = read(directory / "evidence.json")
        envelope = directory / "evidence.dsse.json"
        if not STATEMENT.is_valid(statement) or not consistent(statement):
            return False
        if not envelope.exists():
            return True
        signed = read(envelope)
        return (ENVELOPE.is_valid(signed) and canonical(signed["payload"])
                and all(canonical(item["sig"])
                        for item in signed["signatures"]))
    except ValueError:
        return False


def verify(directory, policy_path, now):
    """Return the trust and its signers, or the diagnostic code."""
    policy = read_policy(policy_path)
    if not valid_policy(policy_path, policy) or not valid_export(directory):
        return "AINFRA-E7110"
    contents = (directory / "evidence.json").read_bytes()
    predicate = json.loads(contents)["predicate"]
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
    def setUp(self):
        self.catalog = tomllib.loads((SPEC / "interfaces.toml").read_text())

    def test_cases_of_the_specification(self):
        self.assertEqual(len(self.catalog["case"]), 38)
        for case in self.catalog["case"]:
            with self.subTest(case):
                directory = (SPEC / "examples/export"
                             if case["export"] == "examples"
                             else SPEC / "fixtures/export" / case["export"])
                expected = case["expect"]
                if not expected.startswith("AINFRA-"):
                    expected = (expected, case.get("signers", []))
                policy = SPEC / "fixtures/policies" / f"{case['policy']}.yaml"
                self.assertEqual(verify(directory, policy, NOW), expected)

    def test_schemas_refuse_invalid_files(self):
        directory = SPEC / "fixtures/invalid"
        listed = {entry["file"]: entry for entry in self.catalog["invalid"]}
        self.assertEqual(set(listed),
                         {path.name for path in directory.iterdir()})
        for name, entry in listed.items():
            with self.subTest(name):
                schema = Draft202012Validator(
                    json.loads((SPEC / entry["schema"]).read_text()))
                document = yaml.safe_load((directory / name).read_text())
                self.assertFalse(schema.is_valid(document))


if __name__ == "__main__":
    unittest.main()
