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
  variables { admin_ssh_public_keys = ["ssh-ed25519 AAAA test\nroot:ssh-ed25519 AAAA"] }
  expect_failures = [var.admin_ssh_public_keys]
}
