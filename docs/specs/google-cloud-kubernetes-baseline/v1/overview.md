# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

An operator who knows the Hetzner baseline gets the same private K3s cluster on
Google Compute Engine: the same names for the same inputs, the same outputs,
and the same lifecycle. A workload tool cannot tell the two apart by the shape
of the target.

## Decisions for the owner

1. **K3s on servers, not Google Kubernetes Engine.** This keeps the templates
   comparable and reuses the Ansible part. A managed cluster has no hosts and
   needs a later version of the target contract.
2. **No public address on nodes.** Outbound traffic uses Cloud NAT. The Hetzner
   template gives each node a public address without public ingress. NAT costs
   extra, but a mistake in the firewall then exposes nothing.
3. **No service account on servers.** Pods therefore cannot take Google Cloud
   permissions from the metadata server. A workload that needs Google Cloud
   uses its own federated identity.
4. **The credential is a JSON configuration in a private file.** This works
   with federation, impersonation, and service account keys. The alternative is
   an access token in a variable, which ends after about an hour and cannot
   come from SOPS in practice.
5. **Three zones by default.** The control plane survives the loss of one zone.
   Traffic between zones is billed.
6. **Version 0.1.0 until certified.** The template becomes 1.0.0 after a live
   lifecycle that the owner approves with its cost.

## Limits

The Google images for Debian take users and SSH keys from the metadata server.
The template therefore uses a startup script instead of the cloud-init file of
the Hetzner template. Networks, firewall rules, and routers cannot have labels,
so their ownership shows only in name and description.

## Verification without external cost

All journeys but the last run offline or against a simulated Compute Engine
API. That API starts no machine, so it proves nothing about the first boot,
roles, NAT, or K3s on Google Cloud.
