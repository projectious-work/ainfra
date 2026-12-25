# AWS private K3s baseline

This template provisions a private-management K3s cluster on Amazon EC2, bootstraps pinned K3s with native Ansible, and runs a connector for an
externally managed Cloudflare Tunnel. A public SSH bastion is an explicit,
temporary option and is disabled by default.

It stops after initial cluster membership verification. It does not install
workloads, operate upgrades or backups, manage Cloudflare Access policy, create
tunnel credentials, or provide day-two Kubernetes operations. It does not use
Amazon EKS.

**Not certified.** It was tested only against a simulated AWS API; see
[Validation status](#validation-status).

## Prerequisites and credentials

- OpenTofu `>=1.10.0,<2.0.0`, Ansible Core `>=2.18.0,<3.0.0`, and ainfra;
- an AWS account with a quota for the servers. The default needs six vCPUs of
  the *Running On-Demand Standard instances* quota; new accounts may have less;
- temporary AWS credentials for three credential slots (see below);
- an existing Cloudflare Tunnel, DNS hostname, and Access policy;
- its connector token delivered only through a protected Ansible vars file;
- operator-owned Ed25519 public keys and independently verified host keys; and
- an operator-configured protected backend; the locked baseline uses local
  state for disposable certification only.

The template never generates private keys, passwords, K3s tokens, or tunnel
tokens. Do not commit credentials or state. Production operators should lock a
derivative that replaces the local backend declaration with a capability-tested
encrypted remote backend.

### AWS credentials

The template declares three credential slots, because AWS credentials have three
parts. ainfra gives them to `tofu plan`, `tofu show`, and `tofu apply`, and to
no other process.

| Slot | Variable for OpenTofu |
|---|---|
| `aws-access-key-id` | `AWS_ACCESS_KEY_ID` |
| `aws-secret-access-key` | `AWS_SECRET_ACCESS_KEY` |
| `aws-session-token` | `AWS_SESSION_TOKEN` |

- **Temporary credentials only:** the session token is required, so permanent
  access keys do not work. Use credentials of an assumed role or of IAM
  Identity Center.
- **Minimum scope:** [`docs/iam-policy.json`](docs/iam-policy.json). Replace the
  region in it if you use another one. The list was taken from the calls of the
  provider against the simulated API and is not verified against AWS. The policy
  is not limited to resources of this template, so use a separate account for
  each environment.
- **Account guard:** `account_id` must name the account of the credentials.
  Otherwise planning stops.
- **Source:** the deployment names three profiles in `spec.credentialBindings`.
  The operator defines them in the user or system configuration, never in the
  deployment:

  ```yaml
  # ~/.config/ainfra/config.yaml
  apiVersion: ainfra.projectious.work/v1
  kind: CLIConfig
  credentialProfiles:
    aws-operator-key-id:
      provider: environment
      variable: AWS_ACCESS_KEY_ID
    aws-operator-secret-key:
      provider: environment
      variable: AWS_SECRET_ACCESS_KEY
    aws-operator-session-token:
      provider: environment
      variable: AWS_SESSION_TOKEN
  ```

- **Getting them:** ainfra does not request credentials from AWS. Get them
  yourself directly before planning and again before a later apply or destroy if
  they expired:

  ```sh
  aws sso login --profile <profile>
  eval "$(aws configure export-credentials --profile <profile> --format env)"
  ```

  The profile can use IAM Identity Center or assume a role. The command prints
  the credentials for `eval`; do not log its output.
- **Alternative source:** OpenBao with its AWS secrets plugin can issue the
  credentials as a dynamic secret. The role there must return a session token,
  for example the type `assumed_role`. Three profiles that differ only in
  `field` share one lease. This was not tested with this template. See the ainfra
  documentation on
  [deployment credentials](https://github.com/projectious-work/ainfra/blob/main/docs/content/docs/deployment-credentials.md).
- **Direct-tool equivalent:** set the three variables, then run
  `tofu -chdir=tofu plan`.
- **Expiry:** the credentials must stay valid for the whole apply or destroy.
  Plan for 30 minutes. After an expiry during apply, inspect the state, renew
  the credentials, and create a new plan.
- **Teardown:** destroying the deployment does not end the session. Temporary
  credentials expire on their own; remove the role after the last destroy.

### Image

`image_id` names one exact image, so that a later plan cannot replace servers
because a newer image appeared. Find the current official Debian 13 image:

```sh
aws ec2 describe-images --region eu-central-1 --owners 136693071363 \
  --filters 'Name=name,Values=debian-13-amd64-*' \
  --query 'sort_by(Images,&CreationDate)[-1].[ImageId,Name]' --output text
```

Use `debian-13-arm64-*` for ARM64 server types such as `t4g.medium`. Planning
refuses an image of another publisher, another Debian version, or an
architecture that does not fit the server type.

If Debian withdraws the image later, destroying still works and shows a warning.
Other plans, also the removal of the bastion, are refused until you name a new
image, which replaces all servers. In this case close the bastion with the AWS
CLI, or destroy the deployment.

## Architecture

```text
Cloudflare Access -> external Tunnel -> cloudflared on K3s servers
                                           |
operator network -> temporary bastion -----+-> private node addresses
                                           |
                         VPC, one subnet per zone -> K3s server/agent nodes
```

Nodes have public IPv4 only for outbound package and tunnel connectivity. The
security group and the node firewall accept no connection from the internet;
generated inventory uses private addresses. A derivative can use a NAT gateway
instead, at an additional fixed cost. The bastion has only explicitly allowlisted TCP/22 ingress.

### Pod network access

The firewall on each node lets pods reach other pods, services, and external
addresses. On the nodes themselves, pods reach only the Kubernetes API (6443)
and the kubelet (10250), not SSH or etcd. The private network cannot open
connections to pods through a NodePort or load balancer service. Publish
applications through the tunnel, or add an explicit rule in a derivative.

Pods also reach port 53 in the private network, because the DNS resolver of AWS
has an address there. No node answers on this port.

### AWS specifics

- Control-plane servers are spread over the zones and over separate hardware.
  With one zone, or if a zone fails that holds most servers, the cluster stops.
- Servers have no IAM role. Pods cannot read the instance metadata: it needs a
  session token, whose answer does not travel beyond the server.
- Root volumes are encrypted with the default EBS key of the account. If this is
  a key of your own, the credentials also need permission to use it.
- The user data of a server is readable for everyone who may describe it. It
  contains only the public SSH keys and the host name.
- The cluster has no AWS integration: no load balancers, no EBS volumes for
  pods.

## Variables and costs

The complete versioned native API is in
[`docs/variables.md`](docs/variables.md). Recurring costs include EC2
servers, EBS volumes, one public IPv4 address per server, traffic between zones,
and traffic to the internet. Servers of the `t` families are billed extra for
sustained load above their baseline. The temporary bastion adds
a server and IPv4 charge only while enabled. Cloudflare plan charges and the
OpenTofu backend are externally owned.

## Lifecycle

From a deployment copied from `examples/minimal/`:

Set `path` in `backend.hcl` to an absolute path in a private, backed-up
directory. Every ainfra run uses a fresh workspace. Without this file, or with a
relative path, OpenTofu keeps the state inside a single run: a later apply plan
would create the resources again, and a destroy plan would find nothing.
ainfra refuses such an empty destroy plan. Never change the path while the
deployment exists.

```sh
ainfra doctor
ainfra template lock
ainfra plan
ainfra apply --plan <reviewed-run-id>
ainfra configure --run <applied-run-id>
```

ainfra binds `known_hosts` into the reviewed run and refuses SSH inventory
without it. A new server creates its host key at the first boot, so the first
applied run cannot be configured yet. Read the keys after the apply; the first
boot writes them between `BEGIN SSH HOST KEY KEYS` and `END SSH HOST KEY KEYS`
into the console output, which AWS serves with some delay:

```sh
aws ec2 get-console-output --region eu-central-1 --instance-id <id> \
  --latest --output text
```

Not every server type supports `--latest`; without it, repeat the command until
the output is there. Put the keys into `known_hosts` with the private address of
the server. Then create and apply a new plan, which changes no server, and
configure that run. Do not use an unauthenticated `ssh-keyscan`.

The first boot also upgrades and installs packages. Run
`sudo cloud-init status --wait` on each server before you configure it.

Run configure again in check mode and require zero changes. Verify the tunnel,
node membership, and host fingerprints independently. If a bastion was used,
set `enable_temporary_bastion=false`, create and review a new apply plan, and
confirm through the AWS API that its `temporary=true` resource is absent.

The temporary bastion workflow uses the private node address and OpenSSH
ProxyJump. First verify both host keys as above and add them to `known_hosts`.
Then connect:

```sh
ssh -J ainfra@<bastion-public-ip> ainfra@<node-private-ip>
```

For `ainfra configure`, put the equivalent route in the operator's native SSH
configuration. Ansible uses the route while ainfra independently forces strict
host-key checking against the bound `known_hosts` file:

```sshconfig
Host 10.42.*
  User ainfra
  ProxyJump ainfra@<bastion-public-ip>
  IdentityFile /absolute/operator-owned/path/id_ed25519
```

Before bastion removal, prove the Cloudflare Access hostname reaches the same
private SSH service with host-key checking enabled. After applying the removal
plan, require an empty ownership-scoped provider query for `temporary=true` and
repeat the tunnel connection. Cluster nodes never permit direct public SSH.

### Deploy workloads on the cluster

The template returns one target, `cluster`: the Kubernetes API at the private
address of the first control-plane server, port 6443. After configure and its
check succeeded, export it for a workload tool:

```sh
ainfra target export --run <applied-run-id> --to ./handover
ainfra target verify ./handover --policy target-policy.yaml
```

The target names two things that the operator gives to the workload tool on a
separate, protected way:

- `cluster-admin`: a kubeconfig. K3s writes one to `/etc/rancher/k3s/k3s.yaml`
  on each control-plane server. Replace its server address with the target.
- `cluster-ca`: the certificate authority inside that kubeconfig.

The address is reachable only inside the private network or through the tunnel.
With several control-plane servers it still names only the first one: the
template creates no load balancer. If this server fails, use another one by hand.
See the ainfra documentation on
[target handover](https://github.com/projectious-work/ainfra/blob/main/docs/content/docs/target-handover.md).

Teardown requires a separately reviewed destroy plan and exact apply. After
destroy, list what is left with the ownership tags. Terminated servers stay
visible for about an hour; every other result is a leak:

```sh
aws ec2 describe-tags --region eu-central-1 \
  --filters Name=key,Values=environment Name=value,Values=<environment> \
  --query 'Tags[].[ResourceType,ResourceId]' --output text
```

The external Cloudflare Tunnel is not owned or destroyed by this template;
revoke or retain it according to its separately documented lifecycle.

## Direct native diagnosis

```sh
tofu -chdir=tofu fmt -check
tofu -chdir=tofu init -backend-config=../backend.hcl
tofu -chdir=tofu validate
tofu -chdir=tofu plan -var-file=../terraform.tfvars -out=plan.tfplan
tofu -chdir=tofu apply plan.tfplan
tofu -chdir=tofu output -json ainfra_inventory
ansible-playbook -i inventory.yaml -e @ansible-vars.yaml ansible/site.yml
tofu -chdir=tofu plan -destroy -var-file=../terraform.tfvars -out=destroy.tfplan
tofu -chdir=tofu apply destroy.tfplan
```

ainfra uses Ansible Runner for structured evidence; `ansible-playbook` is the
direct recovery equivalent. Never disable host-key checking or use
`ssh-keyscan` as the trust source.

The unpacked AWS provider needs about 800 MB in each run workspace. Set
[`plugin_cache_dir`](https://opentofu.org/docs/cli/config/config-file/#provider-plugin-cache)
in `~/.tofurc` to share one copy between runs.

## Failure, recovery, and compatibility

Inspect the owning engine and `ainfra status` after any interruption; never
blindly repeat apply or destroy. Loss of `.ainfra/` removes local evidence, not
provider resources. Recover state through the configured backend and verify
provider inventory before continuing.

Breaking native-variable, output, access, or teardown changes require a new
template major version and migration guide. Additive optional inputs may use a
minor release. Supported image and binary upgrades require a new disposable
lifecycle.

## Validation status

Version 0.1.0, 2026-12-25. Passed offline: schema, policy, OpenTofu validation,
plans with a simulated provider, Ansible syntax, and node firewall rules. Passed
against a simulated AWS API with the real provider: apply, inventory, an empty
second plan, bastion removal, recovery after a partial failure, and destroy
without leftovers.

Not tested: a real AWS account, the IAM policy, quotas, cloud-init, Ansible and
K3s on EC2, and networking between real servers. Live certification needs a
separately cost-approved disposable lifecycle. Do not use this template in
production before.
