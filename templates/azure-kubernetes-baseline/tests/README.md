# Validation

Run `./validate.sh` from any directory. It performs the offline certification
subset: ainfra layout checks, OpenTofu formatting/init/validate, plans with a
mocked provider (`tofu/plan.tftest.hcl`), Ansible syntax, native-variable
documentation drift, dependency pins, and security policy.

Run `sudo ./firewall.sh` on Linux after changing the node firewall. It loads the
rendered rules into temporary network namespaces and checks which connections a
pod can open, including the Azure platform addresses. It needs `ip`, `nft`, and
`python3`, leaves the host firewall alone, and is not part of `validate.sh`
because it needs root.

`validate.sh` deliberately does not contact Azure or Cloudflare and is not live
certification evidence. Live acceptance additionally requires cost approval,
reviewed plan/apply/configure/check/reapply/destroy, bastion removal, and a
query proving that the resource group is gone.

`scripts/test-infra` in the repository runs the complete lifecycle through
ainfra, OpenTofu, and the real Azure provider against a simulated API. It
starts no server.
