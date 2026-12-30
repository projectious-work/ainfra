resource "aws_vpc" "private" {
  cidr_block           = var.private_cidr
  enable_dns_support   = true
  enable_dns_hostnames = false
  tags                 = merge(local.ownership_tags, { Name = "${local.name_prefix}-private" })
}

# AWS creates this group with every VPC. Without rules, a resource that joins
# it by mistake gets no access.
resource "aws_default_security_group" "unused" {
  vpc_id = aws_vpc.private.id
  tags   = merge(local.ownership_tags, { Name = "${local.name_prefix}-unused-default" })
}

resource "aws_internet_gateway" "outbound" {
  vpc_id = aws_vpc.private.id
  tags   = merge(local.ownership_tags, { Name = "${local.name_prefix}-outbound" })
}

resource "aws_subnet" "nodes" {
  for_each          = local.zone_cidrs
  vpc_id            = aws_vpc.private.id
  availability_zone = each.key
  cidr_block        = each.value
  # Set here and not on the instances: a stopped instance has no public
  # address, and the provider would then plan to replace it.
  map_public_ip_on_launch = true
  tags                    = merge(local.ownership_tags, { Name = "${local.name_prefix}-nodes-${each.key}" })
}

resource "aws_route_table" "nodes" {
  vpc_id = aws_vpc.private.id
  tags   = merge(local.ownership_tags, { Name = "${local.name_prefix}-nodes" })
}

resource "aws_route" "outbound" {
  route_table_id         = aws_route_table.nodes.id
  destination_cidr_block = local.internet_cidr
  gateway_id             = aws_internet_gateway.outbound.id
}

resource "aws_route_table_association" "nodes" {
  for_each       = aws_subnet.nodes
  subnet_id      = each.value.id
  route_table_id = aws_route_table.nodes.id
}
