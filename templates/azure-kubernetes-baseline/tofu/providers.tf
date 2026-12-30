provider "azurerm" {
  subscription_id = var.subscription_id
  tenant_id       = var.tenant_id
  client_id       = var.client_id

  # The client secret comes only from ARM_CLIENT_SECRET. No other identity of
  # the operator's computer may take part.
  use_cli                   = false
  use_msi                   = false
  use_oidc                  = false
  use_aks_workload_identity = false
  client_certificate        = ""
  client_certificate_path   = ""

  # Registering resource providers would need rights beyond this template.
  resource_provider_registrations = "none"

  features {
    # Azure can accept a resource and fail to provision it. OpenTofu must know such
    # a resource, or neither the next apply nor a destroy can remove it.
    persist_id_on_create_before_polling_for_completion = true

    resource_group {
      # A destroy stops when the group holds resources that are not in the state.
      prevent_deletion_if_contains_resources = true
    }
    virtual_machine {
      delete_os_disk_on_deletion = true
    }
  }
}
