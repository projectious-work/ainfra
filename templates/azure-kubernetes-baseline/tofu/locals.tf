locals {
  name_prefix = "ainfra-${var.environment}"
  ownership_tags = {
    "managed-by"  = "ainfra"
    "template"    = "azure-kubernetes-baseline-v0"
    "environment" = var.environment
  }

  # Azure marks Arm sizes with a "p" among the letters after the CPU count.
  architectures = {
    for size in toset([var.server_type, var.bastion_server_type]) :
    size => strcontains(regex("^Standard_[A-Z]+[0-9]+(?:-[0-9]+)?([a-z]*)", size)[0], "p") ? "arm64" : "amd64"
  }
  image_skus = {
    amd64 = "13-gen2"
    arm64 = "13-arm64"
  }

  cloud_config = base64encode(templatefile("${path.module}/cloud-config.yaml.tftpl", {
    admin_ssh_public_keys = var.admin_ssh_public_keys
  }))
}
