# Plans the module with a simulated provider: no account and no network.
mock_provider "aws" {
  mock_data "aws_ami" {
    defaults = {
      id           = "ami-0123456789abcdef0"
      name         = "debian-13-amd64-20260101-1"
      architecture = "x86_64"
    }
  }
  mock_data "aws_ec2_instance_type" {
    defaults = {
      supported_architectures = ["x86_64"]
    }
  }
}

variables {
  environment           = "phase14"
  account_id            = "123456789012"
  image_id              = "ami-0123456789abcdef0"
  admin_ssh_public_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPhase14 phase14"]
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
    condition = alltrue([
      for server in aws_instance.control_plane :
      server.metadata_options[0].http_tokens == "required" &&
      server.metadata_options[0].http_put_response_hop_limit == 1 &&
      server.root_block_device[0].encrypted
    ])
    error_message = "servers need session-bound metadata requests and encrypted volumes"
  }
  assert {
    condition     = output.temporary_bastion == null
    error_message = "the bastion output must be empty"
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
