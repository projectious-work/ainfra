# Plans with a mocked provider. They need no credential and create nothing.
mock_provider "google" {}

variables {
  environment           = "test"
  project_id            = "example-project"
  admin_ssh_public_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f test"]
  tunnel_hostname       = "k3s-admin.example.invalid"
}

run "defaults" {
  command = plan

  assert {
    condition     = google_compute_instance.control_plane[*].zone == ["europe-west3-a", "europe-west3-b", "europe-west3-c"]
    error_message = "The control plane is not distributed over the zones."
  }
  assert {
    condition     = alltrue([for node in google_compute_instance.control_plane : length(node.network_interface[0].access_config) == 0 && length(node.service_account) == 0])
    error_message = "A node has a public address or a service account."
  }
  assert {
    condition     = length(google_compute_instance.bastion) == 0 && length(google_compute_firewall.bastion) == 0
    error_message = "The bastion is not disabled by default."
  }
  assert {
    condition     = google_compute_firewall.nodes.source_ranges == toset(["10.42.0.0/16"])
    error_message = "Nodes accept traffic from outside the private network."
  }
  assert {
    condition = google_compute_firewall.nodes.target_tags == toset(["ainfra-test-node"]) && toset([
      for rule in google_compute_firewall.nodes.allow : join(" ", concat([rule.protocol], rule.ports == null ? [] : rule.ports))
    ]) == toset(["icmp", "tcp 22 2379-2380 6443 10250", "udp 8472"])
    error_message = "The ports of the nodes differ from the specification."
  }
  assert {
    condition = alltrue([for node in google_compute_instance.control_plane :
      node.tags == toset(["ainfra-test-node"]) && startswith(node.name, "ainfra-test-control-") &&
      node.labels == tomap({
        "managed-by" = "ainfra", "template" = "google-cloud-kubernetes-baseline-v1", "environment" = "test", "role" = "control-plane"
      }) &&
      node.boot_disk[0].initialize_params[0].labels == tomap({
        "managed-by" = "ainfra", "template" = "google-cloud-kubernetes-baseline-v1", "environment" = "test"
      })
    ])
    error_message = "A node misses its tag, name, or ownership labels."
  }
  assert {
    condition = alltrue([for node in google_compute_instance.control_plane :
      node.boot_disk[0].initialize_params[0].image == "projects/debian-cloud/global/images/family/debian-13" &&
      node.shielded_instance_config[0].enable_secure_boot && node.shielded_instance_config[0].enable_vtpm &&
      node.shielded_instance_config[0].enable_integrity_monitoring
    ])
    error_message = "A node has another image or starts without Secure Boot."
  }
  assert {
    condition = alltrue([for node in google_compute_instance.control_plane :
      node.metadata["block-project-ssh-keys"] == "TRUE" && node.metadata["enable-oslogin"] == "FALSE" &&
      node.metadata["enable-guest-attributes"] == "TRUE" && node.metadata["serial-port-enable"] == "FALSE" &&
      node.metadata["ssh-keys"] == "ainfra:${var.admin_ssh_public_keys[0]}" &&
      node.metadata["startup-script"] == file("./startup-script.sh")
    ])
    error_message = "The metadata of a node allows other access or hides its host keys."
  }
  assert {
    condition = alltrue([for name in [
      google_compute_network.private.name, google_compute_subnetwork.nodes.name, google_compute_router.egress.name,
      google_compute_router_nat.egress.name, google_compute_firewall.nodes.name
    ] : startswith(name, "ainfra-test-")])
    error_message = "A resource without labels cannot be recognized by its name."
  }
}

run "workers" {
  command = plan
  variables { worker_count = 4 }

  assert {
    condition = (
      google_compute_instance.worker[*].zone == ["europe-west3-a", "europe-west3-b", "europe-west3-c", "europe-west3-a"] &&
      alltrue([for node in google_compute_instance.worker :
        node.metadata == google_compute_instance.control_plane[0].metadata && node.tags == toset(["ainfra-test-node"]) &&
        node.labels["role"] == "worker" && node.labels["managed-by"] == "ainfra" &&
        node.boot_disk[0].initialize_params[0].labels["managed-by"] == "ainfra" &&
        endswith(node.boot_disk[0].initialize_params[0].image, "/family/debian-13") &&
        length(node.network_interface[0].access_config) == 0 && length(node.service_account) == 0 &&
        node.shielded_instance_config[0].enable_secure_boot && node.shielded_instance_config[0].enable_vtpm &&
        node.shielded_instance_config[0].enable_integrity_monitoring
      ])
    )
    error_message = "A worker is less protected than a control-plane server, or is not distributed over the zones."
  }
}

run "bastion" {
  command = plan
  variables {
    enable_temporary_bastion = true
    bastion_admin_cidrs      = ["198.51.100.0/24"]
  }

  assert {
    condition     = length(google_compute_instance.bastion[0].network_interface[0].access_config) == 1 && google_compute_instance.bastion[0].labels.temporary == "true"
    error_message = "The bastion has no public address or no temporary label."
  }
  assert {
    condition     = google_compute_firewall.bastion[0].source_ranges == toset(["198.51.100.0/24"])
    error_message = "The bastion accepts more than the listed networks."
  }
  assert {
    condition = (
      [for rule in google_compute_firewall.bastion[0].allow : "${rule.protocol} ${join(",", rule.ports)}"] == ["tcp 22"] &&
      google_compute_firewall.bastion[0].target_tags == toset(["ainfra-test-temporary-bastion"]) &&
      google_compute_instance.bastion[0].tags == toset(["ainfra-test-temporary-bastion"])
    )
    error_message = "The bastion accepts more than SSH, or its rule reaches other servers."
  }
  assert {
    condition = alltrue([for server in google_compute_instance.bastion :
      server.metadata == google_compute_instance.control_plane[0].metadata && length(server.service_account) == 0 &&
      server.labels["managed-by"] == "ainfra" && server.labels["environment"] == "test" &&
      server.boot_disk[0].initialize_params[0].labels["managed-by"] == "ainfra" &&
      endswith(server.boot_disk[0].initialize_params[0].image, "/family/debian-13") &&
      server.shielded_instance_config[0].enable_secure_boot && server.shielded_instance_config[0].enable_vtpm &&
      server.shielded_instance_config[0].enable_integrity_monitoring
    ])
    error_message = "The bastion is less protected than a node."
  }
}

run "arm" {
  command = plan
  variables {
    machine_type   = "c4a-standard-2"
    boot_disk_type = "hyperdisk-balanced"
  }

  assert {
    condition     = endswith(google_compute_instance.control_plane[0].boot_disk[0].initialize_params[0].image, "/family/debian-13-arm64") && length(google_compute_instance.control_plane[0].shielded_instance_config) == 0
    error_message = "An Arm machine does not get the Arm image."
  }
}

run "bastion_needs_a_source" {
  command = plan
  variables { enable_temporary_bastion = true }
  expect_failures = [var.bastion_admin_cidrs]
}

run "bastion_refuses_wide_sources" {
  command = plan
  variables { bastion_admin_cidrs = ["198.51.0.0/16"] }
  expect_failures = [var.bastion_admin_cidrs]
}

run "zones_belong_to_the_region" {
  command = plan
  variables { region = "europe-west4" }
  expect_failures = [var.zones]
}

run "c4_needs_hyperdisk" {
  command = plan
  variables { machine_type = "c4a-standard-2" }
  expect_failures = [var.boot_disk_type]
}

# A second line would add a key for another user to the metadata.
run "keys_have_one_line" {
  command = plan
  variables { admin_ssh_public_keys = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f test\nroot:ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"] }
  expect_failures = [var.admin_ssh_public_keys]
}

# One value outside the specification for every restricted input.
run "refuses_environment_1" {
  command = plan
  variables { environment = "Prod" }
  expect_failures = [var.environment]
}

run "refuses_project_id_1" {
  command = plan
  variables { project_id = "1project" }
  expect_failures = [var.project_id]
}

run "refuses_region_1" {
  command = plan
  variables { region = "europe" }
  expect_failures = [var.region]
}

run "refuses_zones_1" {
  command = plan
  variables { zones = [] }
  expect_failures = [var.zones]
}

run "refuses_zones_2" {
  command = plan
  variables { zones = ["europe-west3-a", "europe-west3-a"] }
  expect_failures = [var.zones]
}

run "refuses_control_plane_count_1" {
  command = plan
  variables { control_plane_count = 2 }
  expect_failures = [var.control_plane_count]
}

run "refuses_worker_count_1" {
  command = plan
  variables { worker_count = 21 }
  expect_failures = [var.worker_count]
}

run "refuses_worker_count_2" {
  command = plan
  variables { worker_count = 1.5 }
  expect_failures = [var.worker_count]
}

run "refuses_image_1" {
  command = plan
  variables { image = "debian-12" }
  expect_failures = [var.image]
}

run "refuses_machine_type_1" {
  command = plan
  variables { machine_type = "g2-standard-4" }
  expect_failures = [var.machine_type]
}

run "refuses_machine_type_2" {
  command = plan
  variables { machine_type = "ct6e-standard-1t" }
  expect_failures = [var.machine_type]
}

run "refuses_machine_type_3" {
  command = plan
  variables { machine_type = "a2-highgpu-1g" }
  expect_failures = [var.machine_type]
}

run "refuses_bastion_machine_type_1" {
  command = plan
  variables { bastion_machine_type = "g2-standard-4" }
  expect_failures = [var.bastion_machine_type]
}

run "refuses_boot_disk_type_1" {
  command = plan
  variables { boot_disk_type = "pd-standard" }
  expect_failures = [var.boot_disk_type]
}

run "refuses_boot_disk_size_gb_1" {
  command = plan
  variables { boot_disk_size_gb = 10 }
  expect_failures = [var.boot_disk_size_gb]
}

run "refuses_private_cidr_1" {
  command = plan
  variables { private_cidr = "10.42.0.5/16" }
  expect_failures = [var.private_cidr]
}

run "refuses_private_cidr_2" {
  command = plan
  variables { private_cidr = "203.0.113.0/24" }
  expect_failures = [var.private_cidr]
}

run "refuses_private_cidr_3" {
  command = plan
  variables { private_cidr = "10.0.0.0/8" }
  expect_failures = [var.private_cidr]
}

run "refuses_bastion_admin_cidrs_1" {
  command = plan
  variables { bastion_admin_cidrs = ["198.51.100.7/24"] }
  expect_failures = [var.bastion_admin_cidrs]
}

run "refuses_bastion_admin_cidrs_2" {
  command = plan
  variables { bastion_admin_cidrs = ["2001:db8::/64"] }
  expect_failures = [var.bastion_admin_cidrs]
}

run "refuses_admin_ssh_public_keys_1" {
  command = plan
  variables { admin_ssh_public_keys = [] }
  expect_failures = [var.admin_ssh_public_keys]
}

run "refuses_admin_ssh_public_keys_2" {
  command = plan
  variables { admin_ssh_public_keys = ["ssh-ed25519 A"] }
  expect_failures = [var.admin_ssh_public_keys]
}

run "refuses_tunnel_hostname_1" {
  command = plan
  variables { tunnel_hostname = "a..b" }
  expect_failures = [var.tunnel_hostname]
}
