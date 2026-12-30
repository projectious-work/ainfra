output "ainfra_inventory" {
  description = "Secret-free inventory and deployment target using private management addresses."
  sensitive   = false
  value = {
    schema_version = "2"
    hosts = merge(
      {
        for index, server in azurerm_linux_virtual_machine.control_plane : server.name => {
          groups = ["k3s_cluster", "k3s_servers"]
          connection = {
            type    = "ssh"
            address = azurerm_network_interface.control_plane[index].private_ip_address
            user    = "ainfra"
            port    = 22
          }
        }
      },
      {
        for index, server in azurerm_linux_virtual_machine.worker : server.name => {
          groups = ["k3s_agents", "k3s_cluster"]
          connection = {
            type    = "ssh"
            address = azurerm_network_interface.worker[index].private_ip_address
            user    = "ainfra"
            port    = 22
          }
        }
      },
    )
    targets = {
      cluster = {
        capabilities = ["kubernetes"]
        # Every server has the same type and runs workloads.
        platforms = [{
          os           = "linux"
          architecture = local.architectures[var.server_type]
        }]
        endpoints = [{
          protocol   = "kubernetes"
          network    = "private"
          address    = azurerm_network_interface.control_plane[0].private_ip_address
          port       = 6443
          credential = "cluster-admin"
          trust      = "cluster-ca"
        }]
        references = {
          credentials = { "cluster-admin" = { type = "kubeconfig" } }
          trust       = { "cluster-ca" = { type = "x509-ca" } }
        }
      }
    }
  }
}

output "temporary_bastion" {
  description = "Non-secret temporary bastion facts for initial access and removal review."
  sensitive   = false
  value = var.enable_temporary_bastion ? {
    name        = azurerm_linux_virtual_machine.bastion[0].name
    public_ipv4 = azurerm_public_ip.bastion[0].ip_address
  } : null
}

output "management" {
  description = "Non-secret supported management endpoint after bastion removal."
  sensitive   = false
  value = {
    tunnel_hostname = var.tunnel_hostname
    private_cidr    = var.private_cidr
  }
}

output "ownership" {
  description = "Tags bounding direct provider teardown verification."
  value       = local.ownership_tags
  sensitive   = false
}

output "resource_group" {
  description = "Resource group that contains every resource of the deployment."
  value       = azurerm_resource_group.cluster.name
  sensitive   = false
}
