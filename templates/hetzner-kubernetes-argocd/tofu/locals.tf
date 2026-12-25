locals {
  name_prefix = "ainfra-${var.environment}"
  ownership_labels = {
    "managed-by"  = "ainfra"
    "template"    = "hetzner-kubernetes-argocd-v1"
    "environment" = var.environment
  }
}
