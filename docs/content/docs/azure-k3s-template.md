---
title: Azure private K3s template
weight: 49
---

`templates/azure-kubernetes-baseline` builds the same private K3s cluster on
Microsoft Azure as the [Hetzner template](/docs/hetzner-k3s-template/). It is a
**draft**: it was tested with a mocked provider and a simulated Azure API, and
has never run on real Azure.

It returns one [target](/docs/target-handover/), `cluster`: the Kubernetes API
at the private address of the first control-plane server.

## What it creates

One resource group with a virtual network, a NAT gateway for outbound traffic,
a network security group, and one Debian 13 virtual machine per node,
distributed over availability zones. Nodes have no public address and no cloud
identity. A temporary bastion with public SSH is off by default.

## What you need

- A subscription in which `Microsoft.Compute` and `Microsoft.Network` are
  registered, with quota for 6 vCPUs for the default size.
- A service principal with the role *Contributor* on this subscription. Bind
  its client secret to the slot `azure-client-secret`, see
  [deployment credentials](/docs/deployment-credentials/).
- An existing Cloudflare Tunnel, as for the Hetzner template.

Virtual machines, disks, the NAT gateway, public addresses, and traffic cost
money. After a destroy, check that nothing is left:

```sh
az group exists --name ainfra-<environment>
```

The template README describes variables, lifecycle, recovery, and the
differences from the Hetzner template.
