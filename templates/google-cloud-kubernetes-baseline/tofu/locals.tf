locals {
  name_prefix = "ainfra-${var.environment}"
  ownership_labels = {
    "managed-by"  = "ainfra"
    "template"    = "google-cloud-kubernetes-baseline-v1"
    "environment" = var.environment
  }
  # Networks, firewall rules, and routers have no labels in Google Cloud.
  ownership_description = join(" ", [
    for key, value in local.ownership_labels : "${key}=${value}"
  ])

  node_tag    = "${local.name_prefix}-node"
  bastion_tag = "${local.name_prefix}-temporary-bastion"

  node_architecture    = can(regex("^(c4a|n4a|t2a)-", var.machine_type)) ? "arm64" : "amd64"
  bastion_architecture = can(regex("^(c4a|n4a|t2a)-", var.bastion_machine_type)) ? "arm64" : "amd64"
  images = {
    amd64 = "projects/debian-cloud/global/images/family/${var.image}"
    arm64 = "projects/debian-cloud/global/images/family/${var.image}-arm64"
  }

  # The Google guest agent creates the user "ainfra" from ssh-keys, with sudo
  # rights. It publishes the host keys of the machine as guest attributes, so
  # that an operator can verify them through the authenticated Google API.
  instance_metadata = {
    "block-project-ssh-keys"  = "TRUE"
    "enable-guest-attributes" = "TRUE"
    "enable-oslogin"          = "FALSE"
    "serial-port-enable"      = "FALSE"
    "ssh-keys"                = join("\n", [for key in var.admin_ssh_public_keys : "ainfra:${key}"])
    "startup-script"          = file("${path.module}/startup-script.sh")
  }
}
