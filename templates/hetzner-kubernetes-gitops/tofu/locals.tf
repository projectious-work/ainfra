locals {
  name_prefix = "ainfra-${var.environment}"
  ownership_labels = {
    "managed-by"  = "ainfra"
    "template"    = "hetzner-kubernetes-gitops-v1"
    "environment" = var.environment
  }
}
