"""Verify template catalogs without ainfra.

`verify` is a complete consumer of template-catalog@v1 for documents that are
already valid against their schemas. It shares no code with ainfra. The test
compares its decisions with every case of the specification.
"""

import base64
import json
import tomllib
import unittest
from datetime import UTC, datetime, timedelta
from pathlib import Path

import yaml
from cryptography.exceptions import InvalidSignature
from cryptography.hazmat.primitives.serialization import load_der_public_key

SPEC = (Path(__file__).resolve().parents[1]
        / "docs/specs/template-catalog/v1")
NOW = datetime(2026, 12, 25, 12, tzinfo=UTC)
PAYLOAD_TYPE = "application/vnd.projectious.ainfra.catalog.v1+json"


def signed_by(signer, envelope, message, now):
    """Whether one signer of the policy confirmed the message."""
    start = datetime.fromisoformat(
        signer.get("notBefore", "2000-01-01T00:00:00Z"))
    end = datetime.fromisoformat(
        signer.get("notAfter", "9999-01-01T00:00:00Z"))
    if signer.get("revoked") == "true" or not start <= now <= end:
        return False
    key = load_der_public_key(base64.b64decode(signer["publicKey"]))
    for signature in envelope["signatures"]:
        try:
            key.verify(base64.b64decode(signature["sig"]), message)
        except InvalidSignature:
            continue
        return True
    return False


def verify(directory, policy, now):
    """Return trust, signers, and accepted versions, or the diagnostic."""
    document = (directory / "catalog.json").read_bytes()
    catalog, names = json.loads(document), []
    path = directory / "catalog.dsse.json"
    trust = "signed" if path.exists() and policy.get("signers") else "unsigned"
    if trust == "unsigned" and policy.get("unsigned") != "allow":
        return "AINFRA-E7802"
    if trust == "signed":
        envelope = json.loads(path.read_bytes())
        if (envelope["payloadType"] != PAYLOAD_TYPE
                or base64.b64decode(envelope["payload"]) != document):
            return "AINFRA-E7802"
        kind = PAYLOAD_TYPE.encode()
        message = b"DSSEv1 %d %s %d %s" % (
            len(kind), kind, len(document), document)
        names = sorted(signer["name"] for signer in policy["signers"]
                       if signed_by(signer, envelope, message, now))
        if len(names) < int(policy.get("threshold", 1)):
            return "AINFRA-E7802"
    if catalog["name"] not in policy["catalogs"]:
        return "AINFRA-E7802"
    amount, unit = policy["maximumAge"][:-1], policy["maximumAge"][-1]
    maximum = timedelta(**{{"h": "hours", "m": "minutes"}[unit]: int(amount)})
    age = now - datetime.fromisoformat(catalog["issuedAt"])
    if (age > maximum or age < timedelta(minutes=-5)
            or catalog["sequence"] < int(policy.get("minimumSequence", 1))):
        return "AINFRA-E7803"
    required = set(policy.get("attestations", []))
    accepted = [
        entry["version"] for entry in catalog["templates"]
        if entry["status"]["state"] != "revoked"
        and required <= {value["type"]
                         for value in entry.get("attestations", [])}]
    return trust, names, accepted


class CatalogVerifierTest(unittest.TestCase):
    def test_cases_of_the_specification(self):
        cases = tomllib.loads((SPEC / "interfaces.toml").read_text())["case"]
        self.assertGreater(len(cases), 10)
        for case in cases:
            with self.subTest(case):
                directory = (SPEC / "examples/catalog"
                             if case["catalog"] == "examples"
                             else SPEC / "fixtures/catalogs" / case["catalog"])
                policy = yaml.load(
                    (SPEC / "fixtures/policies"
                     / f"{case['policy']}.yaml").read_text(),
                    Loader=yaml.BaseLoader)
                expected = case["expect"]
                if not expected.startswith("AINFRA-"):
                    expected = (expected, case["signers"], case["accepted"])
                self.assertEqual(verify(directory, policy, NOW), expected)


if __name__ == "__main__":
    unittest.main()
