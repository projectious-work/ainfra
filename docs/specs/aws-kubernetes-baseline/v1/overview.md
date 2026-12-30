# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

An operator can build the same private K3s cluster on AWS as with the Hetzner
baseline: same access model, same host configuration, same outputs. A workload
tool sees no difference between the two.

## Differences from the Hetzner baseline

| Topic | Hetzner | AWS | Reason |
|---|---|---|---|
| Credentials | one token | three slots, temporary only | AWS credentials have three parts |
| Wrong target | separate project per token | `account_id` guard | The account does not follow from the configuration |
| Placement | one location | one to three zones | Zones fail independently |
| Image | alias `debian-13` | exact `image_id` | The newest image changes and would replace servers |
| SSH keys | registered at the provider | cloud-init only | EC2 accepts one key per server |
| Volumes | part of the server | encrypted root volume | EBS |
| Pod DNS | resolver outside the network | port 53 allowed in the network | The AWS resolver has an address in the VPC |

## Decisions of the owner

1. **Public IPv4 address per node, without public ingress**, as on Hetzner. The
   alternative is a NAT gateway: no public addresses, but a fixed cost per zone.
2. **Temporary credentials only.** Permanent access keys do not work. The
   alternative is a slot with a credentials file, which would allow both but
   could not use dynamic OpenBao secrets.
3. **K3s on EC2, not Amazon EKS.** A managed cluster has no hosts and would need
   another result contract.
4. **Version 0.1.0 until certified.** Version 1.0.0 follows after a live
   lifecycle that the owner approves because of its cost.

## How the credentials get in

ainfra does not request credentials from AWS. The operator gets temporary ones
with the AWS CLI, which sets three environment variables, and binds the slots to
`environment` profiles. A dynamic OpenBao secret is the alternative. Both sources
exist in `deployment-credentials@v1`; the template needs no newer version.

## Limits

One region and one account per deployment. No IPv6, no load balancer for the
Kubernetes API, no AWS integration in the cluster.
