"""Verify handovers without ainfra.

`verify` is a complete consumer of target-handover@v1 for documents that are
already valid against their schemas. It shares no code with ainfra. The test
compares its decisions with every case of the specification.
"""

import base64
import hashlib
import json
import tomllib
import unittest
from datetime import UTC, datetime, timedelta
from pathlib import Path

import yaml
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.serialization import load_der_public_key

SPEC = (Path(__file__).resolve().parents[1]
        / "docs/specs/target-handover/v1")
NOW = datetime(2026, 12, 24, 21, tzinfo=UTC)


def sha256(contents):
    return hashlib.sha256(contents).hexdigest()


def trusted_signers(directory, policy, provenance, now,
                    envelope_name="provenance.dsse.json"):
    """Names of the signers with a valid signature, or None if unsigned."""
    path = directory / envelope_name
    if not path.exists() or not policy.get("signers"):
        return None
    envelope = json.loads(path.read_bytes())
    payload = base64.b64decode(envelope["payload"], validate=True)
    if payload != provenance:
        return []
    kind = envelope["payloadType"].encode()
    message = b"DSSEv1 %d %s %d %s" % (len(kind), kind, len(payload), payload)
    names = []
    for signer in policy["signers"]:
        start = datetime.fromisoformat(
            signer.get("notBefore", "2000-01-01T00:00:00Z"))
        end = datetime.fromisoformat(
            signer.get("notAfter", "9999-01-01T00:00:00Z"))
        if signer.get("revoked") or not start <= now <= end:
            continue
        key = load_der_public_key(base64.b64decode(signer["publicKey"]))
        for signature in envelope["signatures"]:
            try:
                key.verify(base64.b64decode(signature["sig"]), message)
            except InvalidSignature:
                continue
            names.append(signer["name"])
            break
    return sorted(names)


def verify(directory, policy, now):
    """Return the trust and its signers, or the diagnostic code."""
    result, target, provenance = (
        (directory / f"{name}.json").read_bytes()
        for name in ("result", "target", "provenance"))
    statement = json.loads(provenance)
    described, predicate = json.loads(target), statement["predicate"]
    digests = [subject["digest"]["sha256"] for subject in statement["subject"]]
    run = {name: predicate["run"][name]
           for name in ("id", "appliedAt", "completedAt")}
    if (digests != [sha256(result), sha256(target)]
            or described["targets"] != json.loads(result)["targets"]
            or described["result"]["digest"] != f"sha256:{sha256(result)}"
            or described["deployment"] != predicate["deployment"]
            or described["run"] != run):
        return "AINFRA-E7011"

    names = trusted_signers(directory, policy, provenance, now)
    if names is None and policy.get("unsigned") != "allow":
        return "AINFRA-E7011"
    if names is not None and len(names) < policy.get("threshold", 1):
        return "AINFRA-E7011"
    if predicate["deployment"]["name"] not in policy["deployments"]:
        return "AINFRA-E7013"
    amount, unit = policy["maximumAge"][:-1], policy["maximumAge"][-1]
    maximum = timedelta(**{{"h": "hours", "m": "minutes"}[unit]: int(amount)})
    age = now - datetime.fromisoformat(run["completedAt"])
    if age > maximum or age < timedelta(minutes=-5):
        return "AINFRA-E7012"
    offered = {capability for value in described["targets"].values()
               for capability in value["capabilities"]}
    if not set(policy.get("capabilities", [])) <= offered:
        return "AINFRA-E7014"
    return ("unsigned" if names is None else "signed", names or [])


def read_policy(path):
    """Read a policy without letting YAML interpret its times and numbers."""
    policy = yaml.load(path.read_text(), Loader=yaml.BaseLoader)
    for signer in policy.get("signers", []):
        signer["revoked"] = signer.get("revoked") == "true"
    policy["threshold"] = int(policy.get("threshold", 1))
    return policy


class HandoverVerifierTest(unittest.TestCase):
    def test_cases_of_the_specification(self):
        cases = tomllib.loads((SPEC / "interfaces.toml").read_text())["case"]
        self.assertGreater(len(cases), 10)
        for case in cases:
            with self.subTest(case):
                directory = (SPEC / "examples/handover"
                             if case["handover"] == "examples"
                             else SPEC / "fixtures/handover" / case["handover"])
                policy = read_policy(SPEC / "fixtures/policies"
                                     / f"{case['policy']}.yaml")
                expected = case["expect"]
                if not expected.startswith("AINFRA-"):
                    expected = (expected, case.get("signers", []))
                self.assertEqual(verify(directory, policy, NOW), expected)


if __name__ == "__main__":
    unittest.main()
