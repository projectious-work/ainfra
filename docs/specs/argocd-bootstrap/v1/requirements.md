# Requirements

The words **MUST**, **MUST NOT**, and **MAY** are normative requirement levels.
Variables, objects, facts, and messages are defined by
[interfaces.toml](interfaces.toml).

Terms: The *controller* is the program in the cluster that applies the content
of Git. Its *source* is repository, branch, and path. The *handover* is its
first successful sync. *Configure* is the Ansible stage of ainfra, and *check*
is the same stage in check mode.

## Template

- **ACD-001:** The template `hetzner-kubernetes-argocd` MUST build the same
  cluster as `hetzner-kubernetes-baseline` and return the same result. Files
  that both templates share MUST be identical, and a local check MUST prove it.
- **ACD-002:** The template MUST contain the complete manifest of one pinned
  controller version. Configure MUST NOT download a manifest.
- **ACD-003:** ainfra itself MUST NOT gain a command, setting, or dependency for
  Kubernetes, Git, or the controller.
- **ACD-004:** The template MUST run the installation on the first K3s server,
  over the existing SSH access and after all nodes have joined. It MUST NOT
  need a public Kubernetes API.
- **ACD-005:** Configure MUST refuse a missing or invalid variable of
  `[[variable]]` before it changes the controller or its objects.
- **ACD-006:** A cluster MUST have at most one controller. This version supports
  only Argo CD. When the cluster contains the resource definitions of Flux,
  configure MUST fail with the message `other-controller` and change nothing in
  the cluster.
- **ACD-007:** The template MUST NOT write to the repository, create a
  repository, or need more than read access.
- **ACD-008:** Check on a server without K3s, or before the handover, MUST
  change nothing and MUST report the pending bootstrap as a change.
- **ACD-009:** The template MUST NOT expose the web interface or any other
  service of the controller outside the cluster. It MUST NOT set, print, or
  store the initial administrator password that the controller creates.

## Credential and facts

- **ACD-020:** The template MUST declare the credential slot
  `gitops-repository-key` with the phase `configure`, the engine `ansible`, and
  delivery as a private file. The key MUST NOT be accepted as a variable.
- **ACD-021:** Configure MUST write the key to the Secret `ainfra-repository`
  and the verified host keys to the ConfigMap in `[[object]]`. The ConfigMap
  MUST contain no other host key. Configure MUST NOT write the key anywhere else
  on a server.
- **ACD-022:** Tasks that handle the key MUST suppress their output. The key
  MUST NOT appear in state, plans, results, logs, or evidence.
- **ACD-023:** Every configure MUST correct the Secret and the ConfigMap when the
  key or the host keys changed, also after the handover, and MUST then require
  that the controller reads the repository with the new values.
- **ACD-024:** Every configure MUST keep the annotations of the Secret
  `ainfra-cluster` equal to the facts in `[[fact]]`. The Secret MUST contain no
  other annotation that the template wrote, and no secret value.
- **ACD-025:** The controller MUST keep the host keys of the template when the
  repository contains its manifest with other host keys.

## Bootstrap and handover

- **ACD-030:** Before the handover, configure MUST install the controller,
  create the Application, request a sync, and wait for its success. Repeating
  it after a failure MUST be safe and MUST apply corrected inputs.
- **ACD-031:** When the sync does not succeed within `gitops_sync_timeout`,
  configure MUST fail with the message `sync-failed`, which contains the
  repository address and the reason that the controller reports. The servers
  and the cluster MUST stay usable.
- **ACD-032:** After the handover, configure MUST NOT apply the controller
  manifest or the Application, also when the controller has another version.
- **ACD-033:** After the handover, configure and check MUST
  1. fail with `sync-failed` when the controller cannot read the repository,
  2. fail with `other-source` when the controller follows another source than
     the deployment names, and
  3. only report, and not fail, when the content of the repository cannot be
     applied.
- **ACD-034:** Configure without a changed input after the handover MUST report
  no change, also after the controller has upgraded itself.
- **ACD-035:** The handover MUST be read from the field `handover` in
  `[controller]`. Deleting that object starts over with `ACD-030`.

## Teardown

- **ACD-040:** With `gitops_state: teardown`, configure MUST scale the workloads
  in `stopped` of `[controller]` to zero and wait until their pods are gone. It
  MUST NOT delete anything or change an Application.
- **ACD-041:** Configure MUST then list every object that matches `[[outside]]`.
  If one is not named in `gitops_retained_resources`, configure MUST fail with
  the message `resources-left`, which names all of them.
- **ACD-042:** An object that matches `[[outside]]` and is retained MUST be
  named in the output.
- **ACD-043:** With `gitops_state: active`, configure MUST NOT restart what the
  teardown stopped. The documentation MUST state the command that does.
- **ACD-044:** The documentation MUST require this teardown before every destroy
  plan. It MUST state that `ainfra destroy` does not enforce it, that resources
  of unknown kinds are not listed, and that the operator must check the
  provider project afterwards.
- **ACD-045:** `ainfra destroy` MUST work as before, also when the cluster can no
  longer be reached.

## Documentation

- **ACD-050:** The documentation of the template MUST state who owns which
  object, how the controller upgrades itself, how a user reaches the web
  interface and replaces the initial password, how the key is rotated and
  revoked, that the controller accepts only the host keys of the deployment,
  that ainfra cannot check whether the key is read-only, and that the Git
  server needs an address outside the private network.

## Security and data

### Data

| Data | Class | Handling and retention |
|---|---|---|
| Repository key | restricted | Source of the credential profile, a private temporary file during configure, and a Secret in the cluster until the cluster is destroyed |
| Initial administrator password | restricted | Created by the controller as a Secret in the cluster; ainfra never reads it |
| Host keys of the Git server | public | Input of the deployment; their integrity decides trust |
| Repository address and cluster facts | internal | Input, run evidence, and cluster |

K3s stores Secrets in its database on the control-plane servers. This template
does not encrypt that database. Who has root access there, or may read Secrets
in `argocd`, can read the key. A key for one repository with read access
limits the damage. The operator sets its expiry at the Git provider.

### Trust boundaries and access

| Boundary | Authentication and authorization |
|---|---|
| Controller to Git server | SSH with the repository key and verified host keys |
| Repository to cluster | None beyond Git: who can write to the branch controls the cluster. The controller has administrator rights in it. |
| User to web interface | Accounts of the controller. The interface has no address outside the cluster (`ACD-009`). |
| Operator to server | SSH as in the baseline |

The template implements no cryptography of its own. It uses SSH as offered by
the Git server.

Not applicable: tenant boundaries, because one operator owns the cluster, and
passwords for test access (`SDC-005`).

### Threats

| STRIDE | Threat | Control |
|---|---|---|
| Spoofing | A false Git server delivers content | `ACD-021`; no key is accepted on first use |
| Tampering | Somebody changes the controller manifest | `ACD-002`; the lock of ainfra covers the template |
| Tampering | Somebody pushes to the branch | Not preventable here. Protect the branch. |
| Repudiation | Nobody knows which source was reviewed | The inputs are part of the run evidence; `ACD-033` compares them |
| Information disclosure | The key leaks into output or evidence | `ACD-020`, `ACD-022` |
| Denial of service | A wrong input blocks configure | `ACD-031` |
| Denial of service | Forgotten resources cause cost | `ACD-040` to `ACD-044` |
| Elevation of privilege | Somebody signs in to the web interface with the initial password | `ACD-009`; the documentation tells the operator to replace and delete it |
| Elevation of privilege | The key allows writing | `ACD-007`; the operator must check it (`ACD-050`) |
