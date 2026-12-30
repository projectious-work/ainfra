# Plans the module with a simulated provider: no account and no network.
mock_provider "aws" {
  mock_data "aws_ec2_instance_type" {
    defaults = {
      supported_architectures = ["x86_64"]
    }
  }
}

override_data {
  target = data.aws_ami_ids.debian_amd64
  values = { ids = ["ami-0123456789abcdef0"] }
}

override_data {
  target = data.aws_ami_ids.debian_arm64
  values = { ids = [] }
}

variables {
  environment           = "phase14"
  account_id            = "123456789012"
  image_id              = "ami-0123456789abcdef0"
  admin_ssh_public_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA phase14"]
  tunnel_hostname       = "k3s-admin.example.invalid"
}

run "defaults_have_no_public_ingress" {
  command = plan

  assert {
    condition     = length(aws_instance.control_plane) == 3 && length(aws_instance.worker) == 0 && length(aws_instance.bastion) == 0
    error_message = "the default must be three servers without a bastion"
  }
  assert {
    condition     = alltrue([for rule in aws_vpc_security_group_ingress_rule.nodes : rule.cidr_ipv4 == var.private_cidr])
    error_message = "nodes accept connections only from the private network"
  }
  assert {
    condition     = length(aws_vpc_security_group_ingress_rule.bastion) == 0
    error_message = "without a bastion no other ingress rule may exist"
  }
  assert {
    condition     = output.temporary_bastion == null
    error_message = "the bastion output must be empty"
  }
}

run "every_server_is_protected" {
  command = plan
  variables {
    worker_count             = 1
    enable_temporary_bastion = true
    bastion_admin_cidrs      = ["198.51.100.7/32"]
  }

  assert {
    condition = alltrue([
      for server in concat(aws_instance.control_plane, aws_instance.worker, aws_instance.bastion) :
      server.metadata_options[0].http_tokens == "required" &&
      server.metadata_options[0].http_put_response_hop_limit == 1 &&
      server.root_block_device[0].encrypted
    ])
    error_message = "servers need session-bound metadata requests and encrypted volumes"
  }
  assert {
    condition = alltrue([
      for tags in concat(
        [aws_vpc.private.tags, aws_default_security_group.unused.tags, aws_internet_gateway.outbound.tags],
        [aws_route_table.nodes.tags, aws_security_group.nodes.tags, aws_placement_group.control_plane.tags],
        [aws_vpc_security_group_egress_rule.nodes.tags],
        [for subnet in aws_subnet.nodes : subnet.tags],
        [for rule in aws_vpc_security_group_ingress_rule.nodes : rule.tags],
        [for server in concat(aws_instance.control_plane, aws_instance.worker) : server.tags],
        [for server in concat(aws_instance.control_plane, aws_instance.worker) : server.root_block_device[0].tags],
      ) :
      tags["managed-by"] == "ainfra" && tags["template"] == "aws-kubernetes-baseline-v1" &&
      tags["environment"] == "phase14" && !contains(keys(tags), "temporary")
    ])
    error_message = "every resource needs the ownership tags"
  }
  assert {
    condition = alltrue([
      for tags in concat(
        [aws_instance.bastion[0].tags, aws_instance.bastion[0].root_block_device[0].tags],
        [aws_security_group.bastion[0].tags, aws_vpc_security_group_egress_rule.bastion[0].tags],
        [for rule in aws_vpc_security_group_ingress_rule.bastion : rule.tags],
      ) :
      tags["managed-by"] == "ainfra" && tags["template"] == "aws-kubernetes-baseline-v1" &&
      tags["environment"] == "phase14" && tags["temporary"] == "true"
    ])
    error_message = "every resource of the bastion needs the ownership tags and temporary=true"
  }
}

run "bastion_accepts_only_the_named_networks" {
  command = plan
  variables {
    enable_temporary_bastion = true
    bastion_admin_cidrs      = ["198.51.100.7/32", "203.0.113.0/24"]
  }

  assert {
    condition = toset([for rule in aws_vpc_security_group_ingress_rule.bastion : "${rule.cidr_ipv4} ${rule.from_port}-${rule.to_port}"]) == toset([
      "198.51.100.7/32 22-22", "203.0.113.0/24 22-22",
    ])
    error_message = "the bastion must accept SSH from the named networks only"
  }
}

run "smallest_network_is_split_by_zone" {
  command = plan
  variables {
    private_cidr = "192.168.7.0/24"
  }

  assert {
    condition = { for zone, subnet in aws_subnet.nodes : zone => subnet.cidr_block } == {
      "eu-central-1a" = "192.168.7.0/26"
      "eu-central-1b" = "192.168.7.64/26"
      "eu-central-1c" = "192.168.7.128/26"
    }
    error_message = "each zone must get its own quarter of the network"
  }
}

run "refuses_bastion_without_source" {
  command = plan
  variables { enable_temporary_bastion = true }
  expect_failures = [var.bastion_admin_cidrs]
}

run "refuses_wide_bastion_source" {
  command = plan
  variables { bastion_admin_cidrs = ["198.51.0.0/16"] }
  expect_failures = [var.bastion_admin_cidrs]
}

run "refuses_ipv6_bastion_source" {
  command = plan
  variables { bastion_admin_cidrs = ["2001:db8::/64"] }
  expect_failures = [var.bastion_admin_cidrs]
}

run "refuses_public_network" {
  command = plan
  variables { private_cidr = "8.8.0.0/16" }
  expect_failures = [var.private_cidr]
}

run "refuses_even_control_plane" {
  command = plan
  variables { control_plane_count = 2 }
  expect_failures = [var.control_plane_count]
}

run "refuses_zone_of_another_region" {
  command = plan
  variables { region = "eu-west-1" }
  expect_failures = [var.availability_zones]
}

run "refuses_rsa_key" {
  command = plan
  variables { admin_ssh_public_keys = ["ssh-rsa AAAA operator"] }
  expect_failures = [var.admin_ssh_public_keys]
}

run "refuses_image_name" {
  command = plan
  variables { image_id = "debian-13" }
  expect_failures = [var.image_id]
}

run "refuses_bad_environment" {
  command = plan
  variables {
    environment = "Prod"
  }
  expect_failures = [var.environment]
}

run "refuses_short_account" {
  command = plan
  variables {
    account_id = "1234"
  }
  expect_failures = [var.account_id]
}

run "refuses_bad_region" {
  command = plan
  variables {
    region = "Frankfurt"
  }
  expect_failures = [var.region]
}

run "refuses_too_many_workers" {
  command = plan
  variables {
    worker_count = 21
  }
  expect_failures = [var.worker_count]
}

run "refuses_small_volume" {
  command = plan
  variables {
    root_volume_size = 10
  }
  expect_failures = [var.root_volume_size]
}

run "refuses_hostname_with_empty_label" {
  command = plan
  variables {
    tunnel_hostname = "a..b"
  }
  expect_failures = [var.tunnel_hostname]
}

run "refuses_double_zone" {
  command = plan
  variables {
    availability_zones = ["eu-central-1a", "eu-central-1a"]
  }
  expect_failures = [var.availability_zones]
}

run "refuses_no_zone" {
  command = plan
  variables {
    availability_zones = []
  }
  expect_failures = [var.availability_zones]
}

run "refuses_narrow_network" {
  command = plan
  variables {
    private_cidr = "10.42.0.0/25"
  }
  expect_failures = [var.private_cidr]
}

run "refuses_truncated_key" {
  command = plan
  variables {
    admin_ssh_public_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAAAA operator"]
  }
  expect_failures = [var.admin_ssh_public_keys]
}

run "refuses_no_key" {
  command = plan
  variables {
    admin_ssh_public_keys = []
  }
  expect_failures = [var.admin_ssh_public_keys]
}
