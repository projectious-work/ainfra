# Validation

Run `./validate.sh` from any directory. It performs the offline certification
subset: ainfra layout checks, OpenTofu formatting/init/validate, Ansible syntax,
native-variable documentation drift, dependency pins, and security policy.

Run `sudo ./firewall.sh` on Linux after changing the node firewall. It loads the
rendered rules into temporary network namespaces and checks which connections a
pod can open. It needs `ip`, `nft`, and `python3`, leaves the host firewall
alone, and is not part of `validate.sh` because it needs root.

`scripts/test-infra` in the ainfra repository additionally runs the template
against a simulated Compute Engine API.

`validate.sh` deliberately does not contact Google Cloud or Cloudflare and is not live
certification evidence. Live acceptance additionally requires cost approval,
reviewed plan/apply/configure/check/reapply/destroy, bastion removal, and a
ownership-scoped Google Cloud query proving teardown.
