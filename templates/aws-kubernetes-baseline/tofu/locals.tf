locals {
  name_prefix = "ainfra-${var.environment}"
  ownership_tags = {
    "managed-by"  = "ainfra"
    "template"    = "aws-kubernetes-baseline-v1"
    "environment" = var.environment
  }

  # Destination of outbound traffic. No ingress rule may use it.
  internet_cidr = "0.0.0.0/0"

  # A subnet belongs to one zone. The network is split into four parts for up to
  # three zones, so that a zone added at the end leaves the other
  # subnets unchanged. The servers are distributed again nevertheless.
  zone_cidrs = { for index, zone in var.availability_zones : zone => cidrsubnet(var.private_cidr, 2, index) }

  image_architectures = toset(concat(
    length(data.aws_ami_ids.debian_amd64.ids) > 0 ? ["x86_64"] : [],
    length(data.aws_ami_ids.debian_arm64.ids) > 0 ? ["arm64"] : [],
  ))

  server_types = toset(var.enable_temporary_bastion ? [var.server_type, var.bastion_server_type] : [var.server_type])
}
