# Plans with a mocked provider. No Azure account and no network are used.

mock_provider "azurerm" {
  mock_resource "azurerm_network_interface" {
    defaults = {
      id                 = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/mock/providers/Microsoft.Network/networkInterfaces/mock"
      private_ip_address = "10.42.0.4"
    }
  }
  mock_resource "azurerm_network_security_group" {
    defaults = {
      id = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/mock/providers/Microsoft.Network/networkSecurityGroups/mock"
    }
  }
  mock_resource "azurerm_subnet" {
    defaults = {
      id = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/mock/providers/Microsoft.Network/virtualNetworks/mock/subnets/mock"
    }
  }
  mock_resource "azurerm_nat_gateway" {
    defaults = {
      id = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/mock/providers/Microsoft.Network/natGateways/mock"
    }
  }
  mock_resource "azurerm_public_ip" {
    defaults = {
      id         = "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/mock/providers/Microsoft.Network/publicIPAddresses/mock"
      ip_address = "203.0.113.10"
    }
  }
}

variables {
  subscription_id       = "00000000-0000-0000-0000-000000000001"
  tenant_id             = "00000000-0000-0000-0000-000000000002"
  client_id             = "00000000-0000-0000-0000-000000000003"
  environment           = "test"
  tunnel_hostname       = "k3s-admin.example.invalid"
  admin_ssh_public_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJUr/xivKdauua99cMepVVMAGZCE04IK1XLA2HZ9pWsR test"]
}

run "defaults_are_private" {
  command = plan

  assert {
    condition     = length(azurerm_linux_virtual_machine.control_plane) == 3 && length(azurerm_linux_virtual_machine.worker) == 0
    error_message = "the default is three servers without workers"
  }
  assert {
    condition     = [for server in azurerm_linux_virtual_machine.control_plane : server.zone] == ["1", "2", "3"]
    error_message = "the servers must be spread over the zones"
  }
  assert {
    condition     = length(azurerm_public_ip.bastion) == 0 && length(azurerm_linux_virtual_machine.bastion) == 0 && output.temporary_bastion == null
    error_message = "the bastion must be off by default"
  }
  assert {
    condition     = alltrue([for nic in azurerm_network_interface.control_plane : nic.ip_configuration[0].public_ip_address_id == null])
    error_message = "a cluster node must not have a public address"
  }
  assert {
    condition     = !azurerm_subnet.nodes.default_outbound_access_enabled
    error_message = "outbound access must use only the NAT gateway"
  }
  assert {
    condition = toset([
      for rule in azurerm_network_security_group.nodes.security_rule : join(" ", [
        rule.priority, rule.direction, rule.access, rule.protocol, rule.source_port_range,
        rule.destination_address_prefix, rule.destination_port_range, rule.source_address_prefix
      ])
      ]) == toset([
      "100 Inbound Allow Icmp * * * 10.42.0.0/16",
      "110 Inbound Allow Tcp * * 22 10.42.0.0/16",
      "120 Inbound Allow Tcp * * 2379-2380 10.42.0.0/16",
      "130 Inbound Allow Tcp * * 6443 10.42.0.0/16",
      "140 Inbound Allow Tcp * * 10250 10.42.0.0/16",
      "150 Inbound Allow Udp * * 8472 10.42.0.0/16",
      "4096 Inbound Deny * * * * *",
    ])
    error_message = "the rules of the nodes differ from the specification"
  }
  assert {
    condition = alltrue([for server in azurerm_linux_virtual_machine.control_plane :
      server.disable_password_authentication && !server.allow_extension_operations && length(server.identity) == 0 &&
      length(server.boot_diagnostics) == 1 && server.source_image_reference[0].publisher == "Debian" &&
      server.source_image_reference[0].offer == "debian-13" && server.source_image_reference[0].sku == "13-gen2"
    ])
    error_message = "a server has a password, extensions, a cloud identity, no boot log, or another image"
  }
}

run "workers_are_as_private_as_servers" {
  command = plan
  variables {
    worker_count = 4
  }
  assert {
    condition     = [for server in azurerm_linux_virtual_machine.worker : server.zone] == ["1", "2", "3", "1"]
    error_message = "the workers must be spread over the zones"
  }
  assert {
    condition = alltrue([for nic in azurerm_network_interface.worker : nic.ip_configuration[0].public_ip_address_id == null]) && (
      length(azurerm_network_interface_security_group_association.worker) == 4
    )
    error_message = "a worker has a public address or no security group"
  }
  assert {
    condition = alltrue([for server in azurerm_linux_virtual_machine.worker :
      server.disable_password_authentication && !server.allow_extension_operations && length(server.identity) == 0 &&
      length(server.boot_diagnostics) == 1 && server.source_image_reference[0].publisher == "Debian" &&
      server.source_image_reference[0].offer == "debian-13" && server.source_image_reference[0].sku == "13-gen2" &&
      server.tags["role"] == "worker" && server.tags["managed-by"] == "ainfra"
    ])
    error_message = "a worker is less protected than a control-plane server"
  }
}

run "bastion_has_narrow_ingress" {
  command = plan
  variables {
    enable_temporary_bastion = true
    bastion_admin_cidrs      = ["198.51.100.0/24"]
  }
  assert {
    condition = toset([
      for rule in azurerm_network_security_group.bastion[0].security_rule : join(" ", [
        rule.priority, rule.direction, rule.access, rule.protocol, rule.source_port_range,
        rule.destination_address_prefix, rule.destination_port_range, rule.access == "Allow" ? join(",", rule.source_address_prefixes) : rule.source_address_prefix
      ])
      ]) == toset([
      "100 Inbound Allow Tcp * * 22 198.51.100.0/24",
      "4096 Inbound Deny * * * * *",
    ])
    error_message = "the bastion must accept only the operator networks"
  }
  assert {
    condition     = azurerm_linux_virtual_machine.bastion[0].tags["temporary"] == "true"
    error_message = "the bastion must be marked as temporary"
  }
  assert {
    condition = alltrue([for server in azurerm_linux_virtual_machine.bastion :
      server.disable_password_authentication && !server.allow_extension_operations && length(server.identity) == 0 &&
      length(server.boot_diagnostics) == 1 && server.source_image_reference[0].publisher == "Debian" &&
      server.source_image_reference[0].offer == "debian-13" && server.source_image_reference[0].sku == "13-gen2"
    ])
    error_message = "the bastion is less protected than a node"
  }
}

run "result_names_hosts_and_target" {
  command = apply
  variables {
    worker_count = 1
  }
  assert {
    condition     = output.ainfra_inventory.schema_version == "2" && length(output.ainfra_inventory.hosts) == 4
    error_message = "the result must have version 2 and every node"
  }
  assert {
    condition     = output.ainfra_inventory.hosts["ainfra-test-worker-01"].groups == ["k3s_agents", "k3s_cluster"]
    error_message = "a worker must be in the agent group"
  }
  assert {
    condition     = output.ainfra_inventory.targets.cluster.platforms[0].architecture == "amd64"
    error_message = "the default size is AMD64"
  }
}

run "arm_size_selects_arm_image" {
  command = plan
  variables {
    server_type = "Standard_D2pls_v5"
  }
  assert {
    condition     = azurerm_linux_virtual_machine.control_plane[0].source_image_reference[0].sku == "13-arm64"
    error_message = "an Arm size needs the Arm image"
  }
}

run "fewer_zones_than_servers" {
  command = plan
  variables {
    zones = ["2"]
  }
  assert {
    condition     = alltrue([for server in azurerm_linux_virtual_machine.control_plane : server.zone == "2"])
    error_message = "one zone must be enough"
  }
}

run "refuses_bastion_without_source" {
  command = plan
  variables {
    enable_temporary_bastion = true
  }
  expect_failures = [var.bastion_admin_cidrs]
}

run "refuses_open_or_ipv6_source" {
  command = plan
  variables {
    enable_temporary_bastion = true
    bastion_admin_cidrs      = ["0.0.0.0/0", "2001:db8::/64"]
  }
  expect_failures = [var.bastion_admin_cidrs]
}

run "accepts_other_names_of_premium_sizes" {
  command = plan
  variables {
    server_type         = "Standard_DS2_v2"
    bastion_server_type = "Standard_NC24ads_A100_v4"
  }
  assert {
    condition     = azurerm_linux_virtual_machine.control_plane[0].source_image_reference[0].sku == "13-gen2"
    error_message = "both sizes are AMD64"
  }
}

run "refuses_size_without_premium_storage" {
  command = plan
  variables {
    server_type = "Standard_D2_v5"
  }
  expect_failures = [var.server_type]
}

run "refuses_public_network_range" {
  command = plan
  variables {
    private_cidr = "8.8.0.0/16"
  }
  expect_failures = [var.private_cidr]
}

run "refuses_even_control_plane" {
  command = plan
  variables {
    control_plane_count = 2
  }
  expect_failures = [var.control_plane_count]
}

run "refuses_unknown_zone" {
  command = plan
  variables {
    zones = ["1", "4"]
  }
  expect_failures = [var.zones]
}

run "refuses_other_key_types" {
  command = plan
  variables {
    admin_ssh_public_keys = ["sk-ssh-ed25519@openssh.com AAAATEST test"]
  }
  expect_failures = [var.admin_ssh_public_keys]
}

run "refuses_old_size_without_premium_storage" {
  command = plan
  variables {
    server_type = "Standard_D2_v2"
  }
  expect_failures = [var.server_type]
}

run "refuses_host_address_as_network" {
  command = plan
  variables {
    private_cidr = "10.42.0.5/16"
  }
  expect_failures = [var.private_cidr]
}

run "refuses_too_large_network" {
  command = plan
  variables {
    private_cidr = "10.0.0.0/8"
  }
  expect_failures = [var.private_cidr]
}

run "refuses_host_address_as_source" {
  command = plan
  variables {
    bastion_admin_cidrs = ["198.51.100.7/24"]
  }
  expect_failures = [var.bastion_admin_cidrs]
}

run "refuses_empty_hostname_label" {
  command = plan
  variables {
    tunnel_hostname = "a..b"
  }
  expect_failures = [var.tunnel_hostname]
}

run "refuses_incomplete_key" {
  command = plan
  variables {
    admin_ssh_public_keys = ["ssh-ed25519 AAAA test"]
  }
  expect_failures = [var.admin_ssh_public_keys]
}

run "refuses_two_keys_in_one_value" {
  command = plan
  variables {
    admin_ssh_public_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJUr/xivKdauua99cMepVVMAGZCE04IK1XLA2HZ9pWsR a\nssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJUr/xivKdauua99cMepVVMAGZCE04IK1XLA2HZ9pWsR b"]
  }
  expect_failures = [var.admin_ssh_public_keys]
}
