# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
Variables, objects, facts, and messages are defined by
[interfaces.toml](interfaces.toml).

Terms: The *controller* is the program in the cluster that applies the content
of Git. Its *source* is repository, branch, and path. The *handover* is its
first successful sync. *Configure* is the Ansible stage of ainfra, and *check*
is the same stage in check mode.

## Template

- **GOB-001:** The template `hetzner-kubernetes-gitops` MUST build the same
  cluster as `hetzner-kubernetes-baseline` and return the same result. Files
  that both templates share MUST be identical, and a local check MUST prove it.
- **GOB-002:** The template MUST contain the complete manifest of one pinned
  controller version. Configure MUST NOT download a manifest.
- **GOB-003:** ainfra itself MUST NOT gain a command, setting, or dependency for
  Kubernetes, Git, or the controller.
- **GOB-004:** The template MUST run the installation on the first K3s server,
  over the existing SSH access and after all nodes have joined. It MUST NOT
  need a public Kubernetes API.
- **GOB-005:** Configure MUST refuse a missing or invalid variable of
  `[[variable]]` before it changes the controller or its objects.
- **GOB-006:** A cluster MUST have at most one controller. This version supports
  only Flux.
- **GOB-007:** The template MUST NOT write to the repository, create a
  repository, or need more than read access.
- **GOB-008:** Check on a server without K3s, or before the handover, MUST
  change nothing and MUST report the pending bootstrap as a change.

## Credential and facts

- **GOB-020:** The template MUST declare the credential slot
  `gitops-repository-key` with the phase `configure`, the engine `ansible`, and
  delivery as a private file. The key MUST NOT be accepted as a variable.
- **GOB-021:** Configure MUST write the key and the verified host keys of the
  Git server to the Secret in `[[object]]`. It MUST NOT write the key anywhere
  else on a server.
- **GOB-022:** Tasks that handle the key MUST suppress their output. The key
  MUST NOT appear in state, plans, results, logs, or evidence.
- **GOB-023:** Every configure MUST correct the Secret when the key or the host
  keys changed, also after the handover, and MUST then require that the
  controller reads the repository with the new key.
- **GOB-024:** Every configure MUST keep the ConfigMap in `[[object]]` equal to
  the facts in `[[fact]]`. It MUST contain no other entry that the template
  wrote and no secret.

## Bootstrap and handover

- **GOB-030:** Before the handover, configure MUST install the controller,
  create the sync objects, request a sync, and wait for its success. Repeating
  it after a failure MUST be safe and MUST apply corrected inputs.
- **GOB-031:** When the sync does not succeed within `gitops_sync_timeout`,
  configure MUST fail with the message `sync-failed`, which contains the
  repository address and the reason that the controller reports. The servers
  and the cluster MUST stay usable.
- **GOB-032:** After the handover, configure MUST NOT apply the controller
  manifest or the sync objects, also when the controller has another version.
- **GOB-033:** After the handover, configure and check MUST
  1. fail with `sync-failed` when the controller cannot read the repository,
  2. fail with `other-source` when the controller follows another source than
     the deployment names, and
  3. only report, and not fail, when the content of the repository cannot be
     applied.
- **GOB-034:** Configure without a changed input after the handover MUST report
  no change, also after the controller has upgraded itself.
- **GOB-035:** The handover MUST be read from the field `handover` in
  `[controller]`. Deleting that object starts over with `GOB-030`.

## Teardown

- **GOB-040:** With `gitops_state: teardown`, configure MUST suspend every object
  of the kinds in `suspended` of `[controller]`, in all namespaces and the root
  object first. It MUST NOT delete anything.
- **GOB-041:** Configure MUST then list every object that matches `[[outside]]`.
  If one is not named in `gitops_retained_resources`, configure MUST fail with
  the message `resources-left`, which names all of them.
- **GOB-042:** An object that matches `[[outside]]` and is retained MUST be
  named in the output.
- **GOB-043:** With `gitops_state: active`, configure MUST NOT resume what is
  suspended. The documentation MUST state the command that does.
- **GOB-044:** The documentation MUST require this teardown before every destroy
  plan. It MUST state that `ainfra destroy` does not enforce it, that resources
  of unknown kinds are not listed, and that the operator must check the
  provider project afterwards.
- **GOB-045:** `ainfra destroy` MUST work as before, also when the cluster can no
  longer be reached.

## Documentation

- **GOB-050:** The documentation of the template MUST state who owns which
  object, how the controller upgrades itself, how the key is rotated and
  revoked, that ainfra cannot check whether the key is read-only, and that the
  Git server needs an address outside the private network.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Repository key | restricted | Source of the credential profile, a private temporary file during configure, and a Secret in the cluster until the cluster is destroyed |
| Host keys of the Git server | public | Input of the deployment; their integrity decides trust |
| Repository address and cluster facts | internal | Input, run evidence, and cluster |

K3s stores Secrets in its database on the control-plane servers. This template
does not encrypt that database. Who has root access there, or may read Secrets
in `flux-system`, can read the key. A key for one repository with read access
limits the damage. The operator sets its expiry at the Git provider.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Controller to Git server | SSH with the repository key and verified host keys |
| Repository to cluster | None beyond Git: who can write to the branch controls the cluster. The controller has administrator rights in it. |
| Operator to server | SSH as in the baseline |

The template implements no cryptography of its own. It uses SSH as offered by
the Git server.

Not applicable: tenant boundaries, because one operator owns the cluster, and
passwords for test access (`SDC-005`).

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | A false Git server delivers content | `GOB-021`; no key is accepted on first use |
| Tampering | Somebody changes the controller manifest | `GOB-002`; the lock of ainfra covers the template |
| Tampering | Somebody pushes to the branch | Not preventable here. Protect the branch. |
| Repudiation | Nobody knows which source was reviewed | The inputs are part of the run evidence; `GOB-033` compares them |
| Information disclosure | The key leaks into output or evidence | `GOB-020`, `GOB-022` |
| Denial of service | A wrong input blocks configure | `GOB-031` |
| Denial of service | Forgotten resources cause cost | `GOB-040` to `GOB-044` |
| Elevation of privilege | The key allows writing | `GOB-007`; the operator must check it (`GOB-050`) |
