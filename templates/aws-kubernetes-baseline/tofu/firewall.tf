locals {
  # The node firewall in ansible/roles/firewall has the same rules.
  node_ingress = {
    icmp    = { protocol = "icmp", from = -1, to = -1, description = "Private-network diagnostics only" }
    ssh     = { protocol = "tcp", from = 22, to = 22, description = "Private SSH management" }
    etcd    = { protocol = "tcp", from = 2379, to = 2380, description = "Private K3s etcd peer and client traffic" }
    api     = { protocol = "tcp", from = 6443, to = 6443, description = "Private Kubernetes API traffic" }
    kubelet = { protocol = "tcp", from = 10250, to = 10250, description = "Private kubelet traffic" }
    flannel = { protocol = "udp", from = 8472, to = 8472, description = "Private Flannel VXLAN traffic" }
  }
}

resource "aws_security_group" "nodes" {
  name        = "${local.name_prefix}-nodes"
  description = "K3s nodes without public ingress"
  vpc_id      = aws_vpc.private.id
  tags        = merge(local.ownership_tags, { Name = "${local.name_prefix}-nodes" })
}

resource "aws_vpc_security_group_ingress_rule" "nodes" {
  for_each          = local.node_ingress
  security_group_id = aws_security_group.nodes.id
  cidr_ipv4         = aws_vpc.private.cidr_block
  ip_protocol       = each.value.protocol
  from_port         = each.value.from
  to_port           = each.value.to
  description       = each.value.description
  tags              = merge(local.ownership_tags, { Name = "${local.name_prefix}-nodes-${each.key}" })
}

resource "aws_vpc_security_group_egress_rule" "nodes" {
  security_group_id = aws_security_group.nodes.id
  cidr_ipv4         = local.internet_cidr
  ip_protocol       = "-1"
  description       = "Outbound package, tunnel, and cluster traffic"
  tags              = merge(local.ownership_tags, { Name = "${local.name_prefix}-nodes-outbound" })
}

resource "aws_security_group" "bastion" {
  count       = var.enable_temporary_bastion ? 1 : 0
  name        = "${local.name_prefix}-temporary-bastion"
  description = "Temporary SSH bastion"
  vpc_id      = aws_vpc.private.id
  tags        = merge(local.ownership_tags, { Name = "${local.name_prefix}-temporary-bastion", temporary = "true" })
}

resource "aws_vpc_security_group_ingress_rule" "bastion" {
  for_each          = var.enable_temporary_bastion ? toset(var.bastion_admin_cidrs) : toset([])
  security_group_id = aws_security_group.bastion[0].id
  cidr_ipv4         = each.value
  ip_protocol       = "tcp"
  from_port         = 22
  to_port           = 22
  description       = "Temporary operator SSH ingress"
  tags              = merge(local.ownership_tags, { Name = "${local.name_prefix}-temporary-bastion", temporary = "true" })
}

resource "aws_vpc_security_group_egress_rule" "bastion" {
  count             = var.enable_temporary_bastion ? 1 : 0
  security_group_id = aws_security_group.bastion[0].id
  cidr_ipv4         = local.internet_cidr
  ip_protocol       = "-1"
  description       = "Outbound package traffic and SSH to the nodes"
  tags              = merge(local.ownership_tags, { Name = "${local.name_prefix}-temporary-bastion-outbound", temporary = "true" })
}
