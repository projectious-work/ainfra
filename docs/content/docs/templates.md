---
title: Templates
weight: 60
---

Templates are self-contained, reviewable infrastructure environments for
specific AI-agent workloads. Phase 8 defines the released authoring contract;
Phase 9 ships the first provider-backed production candidate after offline
conformance and a cost-approved disposable live certification.

## Hetzner private K3s production candidate

`templates/hetzner-kubernetes-baseline` provisions private-management Hetzner
nodes, bootstraps pinned K3s, and runs a connector for an externally managed
Cloudflare Tunnel. Public SSH exists only through an opt-in temporary bastion
with a narrow source allowlist.

The candidate has complete native-variable documentation, offline conformance
coverage, and Phase 9 certification evidence. The certified lifecycle created
three private K3s control-plane nodes, verified convergence and tunnel-only
administration, removed the temporary bastion, destroyed the exact reviewed
resources, and independently confirmed that no owned Hetzner resources
remained. Every new deployment still requires its own authorization, trust
bootstrap, validation, and teardown evidence.

## AWS private K3s template

`templates/aws-kubernetes-baseline` builds the same cluster on Amazon EC2, with
the same outputs and host configuration. It is **not certified**: it was tested
only against a simulated AWS API, never in a real account. See its
[README](https://github.com/projectious-work/ainfra/blob/main/templates/aws-kubernetes-baseline/README.md)
for credentials, costs, and limits.

## Azure private K3s draft

`templates/azure-kubernetes-baseline` builds the same cluster on Microsoft
Azure. It has not run on real Azure yet; see
[its page](/docs/azure-k3s-template/).

## Google Cloud private K3s draft

`templates/google-cloud-kubernetes-baseline` builds the same kind of cluster on
Google Compute Engine. The servers have no public address and no service
account, use Cloud NAT for outbound traffic, and are distributed over the zones
of one region. Variables, outputs, and lifecycle follow the Hetzner template.

It is a draft. It passed offline checks and a complete lifecycle against a
simulated API, but was never deployed to a real Google Cloud project. The
[README](https://github.com/projectious-work/ainfra/tree/v1.x-dev/templates/google-cloud-kubernetes-baseline)
lists what is untested.

## Write a template

Start by copying the
[reference template](https://github.com/projectious-work/ainfra/tree/main/docs/specs/ainfra/v1/examples/template-example).
Keep the applicable authoring layout intact:

```text
README.md
docs/variables.md
tofu/{versions,variables}.tf
tofu/outputs.tf                           # when the template emits outputs
ansible/                                  # when hosts are configurable
tests/{README.md,validate.sh,fixtures/}   # output fixture when inventory exists
```

The template manifest declares identity, engine requirements, inventory and
input/output contracts. OpenTofu owns infrastructure resources; Ansible owns
host configuration. Keep native tool configuration inside those engines rather
than duplicating it in ainfra.

## Authoring workflow

1. Copy the reference template and give the manifest a unique name and version.
2. Declare OpenTofu variables, outputs and required provider versions.
3. Add Ansible inventory/playbooks and map host facts deliberately.
4. Document every supported input in `docs/variables.md`.
5. Write the lifecycle guide in `README.md`, including prerequisites,
   architecture, network exposure, costs, failure handling and teardown.
6. Create a clean-room fixture and make `tests/validate.sh` exercise it.
7. Run the local conformance gate and native validation:

   ```sh
   ainfra doctor template . --format json
   ./tests/validate.sh
   ```

Your editor can suggest fields and show the findings of doctor; see
[Editor Integration](/docs/editor/).

`ainfra doctor template` validates the portable authoring contract. It reports
native OpenTofu and Ansible validation as delegated, so the clean-room script
must run compatible tools itself. A passing doctor report is not authorization
to create billable resources; obtain explicit approval immediately before any
live provider lifecycle.

## Credentials

Declare every credential that OpenTofu or Ansible needs in `spec.credentials`:
its name, engine, phases, and the environment variable that receives the value
or the path of a private file. A template cannot select a source. The operator
does that with a [profile](/docs/deployment-credentials/). Document the minimum
scope, expiry, and teardown of each credential.

## Targets

A result with `schema_version: "2"` also names the places where a workload tool
can deploy:

```json
{
  "schema_version": "2",
  "hosts": {},
  "targets": {
    "cluster": {
      "capabilities": ["kubernetes"],
      "platforms": [{"os": "linux", "architecture": "amd64"}],
      "endpoints": [
        {
          "protocol": "kubernetes",
          "network": "private",
          "address": "10.0.0.2",
          "port": 6443,
          "credential": "cluster-admin",
          "trust": "cluster-ca"
        }
      ],
      "references": {
        "credentials": {"cluster-admin": {"type": "kubeconfig"}},
        "trust": {"cluster-ca": {"type": "x509-ca"}}
      }
    }
  }
}
```

`hosts` has the same rules as in version 1, and `hosts` in this example must
contain your hosts. The capabilities `docker`, `podman`, and `ssh` need an
endpoint with the protocol `ssh`. References contain only names and types,
never a value. Every reference must resolve and be used. Targets do not change
the inventory. Version 1 stays supported. See
[Target Handover](/docs/target-handover/) for the use of targets and the
[schema](https://github.com/projectious-work/ainfra/blob/main/docs/specs/target-handover/v1/schemas/standard-output.schema.json)
for all fields.

## Updates

See [Template Updates](/docs/template-updates/#for-template-authors) for version
numbers, deprecated variables, and `ainfra template migrate`.

## Documentation contract

`docs/variables.md` contains these H2 sections, in order: **OpenTofu
variables**, **Ansible variables**, **Cross-variable rules**, and **Examples**.
The variable tables identify name, type or shape, required/default values,
constraints, sensitivity and description.

The template `README.md` covers prerequisites, architecture, variables,
network, cost, failure, teardown, compatibility and validation. Never put a
credential in the manifest, fixture, README or generated evidence.

For a complete machine-oriented checklist, see the
[AI template-authoring guide](/docs/template-authoring-ai/). The normative
schema and lifecycle details remain in the
[template contract](https://github.com/projectious-work/ainfra/blob/main/docs/specs/ainfra/v1/08-template-authoring.md).
