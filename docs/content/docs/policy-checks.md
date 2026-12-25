---
title: Policy Checks
weight: 66
description: Let your own rules decide before ainfra changes infrastructure.
---

A *policy check* is a program that decides whether ainfra may continue. ainfra
asks it, enforces the answer, and has no policy language of its own. Open Policy
Agent works directly; any other program works when it reads and writes the JSON
documents below.

## Set up a check with Open Policy Agent

You need Open Policy Agent 1.0 or later.

1. Write the rules to a file outside your deployments, for example
   `/etc/ainfra/policies/limits.rego`:

   ```rego
   package ainfra

   violations contains {
   	"rule": "server-limit",
   	"message": sprintf("the plan creates %d servers, at most 5 are allowed", [servers]),
   } if {
   	servers := sum([change.count |
   		some change in input.plan.resources
   		change.type == "hcloud_server"
   		change.action == "create"
   	])
   	servers > 5
   }

   decision := {"schemaVersion": 1, "decision": "allow", "violations": []} if count(violations) == 0

   decision := {"schemaVersion": 1, "decision": "deny", "violations": violations} if count(violations) > 0
   ```

2. Add the check to your user or system
   [configuration](/docs/configuration/):

   ```yaml
   apiVersion: ainfra.projectious.work/v1
   kind: CLIConfig
   policyChecks:
     company-rules:
       executable: /usr/local/bin/opa
       arguments: [eval, --stdin-input, --format=raw, --data,
                   /etc/ainfra/policies/limits.rego, data.ainfra.decision]
       files: [/etc/ainfra/policies/limits.rego]
       gates: [plan, apply]
   ```

3. Show the active checks:

   ```sh
   ainfra doctor environment
   ```

| Field | Meaning |
|---|---|
| `executable` | Absolute path of the program. It must not be a symbolic link. Homebrew installs links, so name the real file, for example the result of `realpath "$(which opa)"`. |
| `arguments` | Arguments, passed on unchanged and without a shell. |
| `files` | Policy files that the program reads. ainfra verifies them and records their digests. A file that is missing here is neither verified nor recorded. |
| `gates` | When ainfra asks: `plan`, `apply`, `destroy`. |
| `timeout` | From `1s` to `10m`; the default is `30s`. |

The checks of the system file, the user file, and a file selected with
`--config` apply together. No file can change or remove a check of another one.
The configuration of a project cannot contain checks. All these files, the
program, and the policy files must lie outside the deployment, belong to you or
root, and must not be writable by others.

## Gates

| Gate | When | After a denial |
|---|---|---|
| `plan` | After OpenTofu created the plan and before you can use it | The run is removed. |
| `apply` | Directly before `ainfra apply` and `ainfra deploy` change something | The plan and an MCP approval stay usable. |
| `destroy` | Directly before `ainfra destroy` changes something | The plan and an MCP approval stay usable. |

- The gate `plan` also decides about destroy plans. If a rule must not block a
  teardown, test `input.intent == "apply"` in it.
- A check only at `plan` does not cover plans that already exist. Use `apply` as
  well.
- `ainfra configure` has no gate of its own; the gate `apply` of the same run
  covers it.

ainfra continues only when every check answers `allow`. A missing program, a
timeout, or an invalid answer stops the operation, and there is no option to
skip a check. In an emergency, change your own configuration.

## Input and decision

The program receives one JSON document on standard input. This is a shortened
[example](https://github.com/projectious-work/ainfra/blob/main/docs/specs/policy-checks/v1/examples/policy-input.json):

```json
{
  "schemaVersion": 1,
  "gate": "plan",
  "intent": "apply",
  "deployment": {"name": "production", "digest": "sha256:1111..."},
  "template": {"name": "hetzner-kubernetes-baseline", "version": "1.1.0"},
  "plan": {
    "summary": {"create": 4, "update": 0, "delete": 0, "replace": 0, "read": 1, "noOp": 0},
    "resources": [
      {"mode": "managed", "type": "hcloud_server", "action": "create", "count": 3,
       "provider": "registry.opentofu.org/hetznercloud/hcloud"}
    ]
  }
}
```

It contains no values of variables, outputs, or resources, and no resource
names, because they can be secret. A rule about a region or a server size is
therefore not possible. For a local template, `template.source` is only
`local:`.

The program answers on standard output with exit code 0:

```json
{"schemaVersion": 1, "decision": "deny",
 "violations": [{"rule": "server-limit", "message": "at most 5 servers are allowed"}]}
```

`allow` needs an empty list of violations, `deny` at least one. A tool that
reports a violation through its exit code needs a small wrapper program. The
program receives only `HOME`, `PATH`, `SSL_CERT_DIR`, and `SSL_CERT_FILE` from
the environment, and an empty working directory.

## Evidence

The private file `policy.jsonl` of the run contains one line for each check:
the outcome, the violated rules, and the digests of the input, the program, and
the policy files. For a denied plan, only the error message remains.

## Agents

An MCP server uses the checks that were configured when it started. Restart it
after you changed `policyChecks`; changed policy files apply at once. Tools have
no argument to select or skip a check. Text of a check is untrusted data for an
agent.

## Limits

- The checks protect against mistakes and unnoticed violations. They do not
  stop a person, or an agent with that person's rights, who changes the
  configuration.
- They cover only changes through ainfra.
- The program sees a deployment before anybody approved it. If it sends the
  document elsewhere, that service sees it too.

## Errors

| Code | Meaning | What to do |
|---|---|---|
| `AINFRA-E8211` | A check denied the operation | Change the deployment, or ask the owner of the policy. |
| `AINFRA-E8212` | A check gave no valid decision, or it could not be recorded | Run the program by hand and correct it. |
| `AINFRA-E8213` | The setting `policyChecks` is invalid | Correct the configuration. |
| `AINFRA-E8214` | A program, policy file, or configuration file is missing or not trusted | Move it outside the deployment and correct its owner and permissions. |

The complete contract is
[`policy-checks@v1`](https://github.com/projectious-work/ainfra/tree/main/docs/specs/policy-checks/v1).
