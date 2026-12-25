# Checks before the first billable change that the image is an official Debian 13
# image and that the instance types can run it. A lookup of a single image would
# fail when the publisher withdraws it, and nothing could be destroyed then. This
# lookup returns an empty list instead: destroying shows a warning and continues.
data "aws_ami_ids" "debian_amd64" {
  owners             = ["136693071363"]
  include_deprecated = true

  filter {
    name   = "image-id"
    values = [var.image_id]
  }

  filter {
    name   = "name"
    values = ["debian-13-*"]
  }

  filter {
    name   = "architecture"
    values = ["x86_64"]
  }
}

data "aws_ami_ids" "debian_arm64" {
  owners             = ["136693071363"]
  include_deprecated = true

  filter {
    name   = "image-id"
    values = [var.image_id]
  }

  filter {
    name   = "name"
    values = ["debian-13-*"]
  }

  filter {
    name   = "architecture"
    values = ["arm64"]
  }
}

data "aws_ec2_instance_type" "selected" {
  for_each      = local.server_types
  instance_type = each.value

  lifecycle {
    postcondition {
      condition     = length(local.image_architectures) == 1
      error_message = "image_id must be an official Debian 13 image that is available in the region."
    }
    postcondition {
      condition     = length(setsubtract(local.image_architectures, self.supported_architectures)) == 0
      error_message = "the architecture of image_id does not fit the instance type."
    }
  }
}

resource "aws_placement_group" "control_plane" {
  name     = "${local.name_prefix}-control-plane"
  strategy = "spread"
  tags     = merge(local.ownership_tags, { Name = "${local.name_prefix}-control-plane" })
}

resource "aws_instance" "control_plane" {
  count                       = var.control_plane_count
  ami                         = var.image_id
  instance_type               = data.aws_ec2_instance_type.selected[var.server_type].instance_type
  subnet_id                   = aws_subnet.nodes[var.availability_zones[count.index % length(var.availability_zones)]].id
  vpc_security_group_ids      = [aws_security_group.nodes.id]
  placement_group             = aws_placement_group.control_plane.name
  user_data_replace_on_change = true
  tags = merge(local.ownership_tags, {
    Name = "${local.name_prefix}-control-${format("%02d", count.index + 1)}"
    role = "control-plane"
  })
  user_data = templatefile("${path.module}/cloud-config.yaml.tftpl", {
    admin_ssh_public_keys = var.admin_ssh_public_keys
    hostname              = "${local.name_prefix}-control-${format("%02d", count.index + 1)}"
  })

  # Pods must not reach the metadata service: one network hop ends at the node.
  metadata_options {
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  root_block_device {
    encrypted   = true
    volume_type = "gp3"
    volume_size = var.root_volume_size
    tags        = merge(local.ownership_tags, { Name = "${local.name_prefix}-control-${format("%02d", count.index + 1)}" })
  }

  depends_on = [aws_route.outbound, aws_route_table_association.nodes, aws_vpc_security_group_egress_rule.nodes]
}

resource "aws_instance" "worker" {
  count                       = var.worker_count
  ami                         = var.image_id
  instance_type               = data.aws_ec2_instance_type.selected[var.server_type].instance_type
  subnet_id                   = aws_subnet.nodes[var.availability_zones[count.index % length(var.availability_zones)]].id
  vpc_security_group_ids      = [aws_security_group.nodes.id]
  user_data_replace_on_change = true
  tags = merge(local.ownership_tags, {
    Name = "${local.name_prefix}-worker-${format("%02d", count.index + 1)}"
    role = "worker"
  })
  user_data = templatefile("${path.module}/cloud-config.yaml.tftpl", {
    admin_ssh_public_keys = var.admin_ssh_public_keys
    hostname              = "${local.name_prefix}-worker-${format("%02d", count.index + 1)}"
  })

  metadata_options {
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  root_block_device {
    encrypted   = true
    volume_type = "gp3"
    volume_size = var.root_volume_size
    tags        = merge(local.ownership_tags, { Name = "${local.name_prefix}-worker-${format("%02d", count.index + 1)}" })
  }

  depends_on = [aws_route.outbound, aws_route_table_association.nodes, aws_vpc_security_group_egress_rule.nodes]
}

resource "aws_instance" "bastion" {
  count                       = var.enable_temporary_bastion ? 1 : 0
  ami                         = var.image_id
  instance_type               = data.aws_ec2_instance_type.selected[var.bastion_server_type].instance_type
  subnet_id                   = aws_subnet.nodes[var.availability_zones[0]].id
  vpc_security_group_ids      = [aws_security_group.bastion[0].id]
  user_data_replace_on_change = true
  tags = merge(local.ownership_tags, {
    Name      = "${local.name_prefix}-temporary-bastion"
    role      = "bastion"
    temporary = "true"
  })
  user_data = templatefile("${path.module}/cloud-config.yaml.tftpl", {
    admin_ssh_public_keys = var.admin_ssh_public_keys
    hostname              = "${local.name_prefix}-temporary-bastion"
  })

  metadata_options {
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  root_block_device {
    encrypted   = true
    volume_type = "gp3"
    volume_size = 10
    tags        = merge(local.ownership_tags, { Name = "${local.name_prefix}-temporary-bastion", temporary = "true" })
  }

  depends_on = [aws_route.outbound, aws_route_table_association.nodes, aws_vpc_security_group_egress_rule.bastion]
}
