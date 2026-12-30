# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

A template that builds the same private K3s cluster on Microsoft Azure as
`hetzner-kubernetes-baseline` does on Hetzner. An operator who knows one of the
two finds the same files, variable names, outputs, and lifecycle in the other.

## Shape

One resource group holds everything: a virtual network with one subnet, a NAT
gateway for outbound traffic, a closed network security group, and one virtual
machine per node, distributed over availability zones. Ansible then hardens the
machines and installs K3s and the connector of an external Cloudflare Tunnel.

## Decisions for the owner

1. **Virtual machines with K3s instead of AKS.** Only this gives the same
   result as on Hetzner. A managed cluster has no hosts, which the result
   format cannot describe yet.
2. **NAT gateway instead of public addresses on the nodes.** Nodes are not
   addressable from outside at all. The gateway costs a fixed amount, which is
   noticeable for a cluster with one server.
3. **Client secret as credential.** It fits the existing credential slots. A
   federated token without a stored secret would be better, but short-lived
   tokens need a check of their own.
4. **One subscription for each deployment.** The template creates its own
   resource group, which needs rights on the subscription. A template that uses
   an existing group could do with fewer rights, but could not prove by the
   absence of the group that nothing is left.
5. **Pods cannot reach the metadata service of Azure.** Workloads that need a
   cloud identity need another way.

## Limits

The simulated API checks references, address assignment, and deletion order. It
does not know regions, quotas, capacity, images, or prices. Only a
cost-approved run on real Azure can certify the template.
