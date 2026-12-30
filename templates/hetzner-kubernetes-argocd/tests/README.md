# Validation

Run `./validate.sh` from any directory. It performs the offline subset: ainfra
layout checks, OpenTofu formatting/init/validate, Ansible syntax, documentation
of all variables, refused inputs, the teardown list, and the security policy. It also checks that the files shared
with `hetzner-kubernetes-baseline` and `hetzner-kubernetes-gitops` are
identical. Change a shared file there and run `scripts/sync-gitops-template`.

`scripts/test-containers --argocd` runs the template with real Ansible, K3s, and
Argo CD in local containers. `../../hetzner-kubernetes-baseline/tests/firewall.sh`
covers the node firewall of these templates.

None of these contacts Hetzner or Cloudflare. They are not live certification
evidence.
