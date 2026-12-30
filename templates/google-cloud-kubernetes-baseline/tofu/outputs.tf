output "ainfra_inventory" {
  description = "Secret-free inventory and deployment target using private management addresses."
  sensitive   = false
  value = {
    schema_version = "2"
    hosts = merge(
      {
        for index, server in google_compute_instance.control_plane : server.name => {
          groups = ["k3s_cluster", "k3s_servers"]
          connection = {
            type    = "ssh"
            address = google_compute_instance.control_plane[index].network_interface[0].network_ip
            user    = "ainfra"
            port    = 22
          }
        }
      },
      {
        for index, server in google_compute_instance.worker : server.name => {
          groups = ["k3s_agents", "k3s_cluster"]
          connection = {
            type    = "ssh"
            address = google_compute_instance.worker[index].network_interface[0].network_ip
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
          architecture = local.node_architecture
        }]
        endpoints = [{
          protocol   = "kubernetes"
          network    = "private"
          address    = google_compute_instance.control_plane[0].network_interface[0].network_ip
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
    name        = google_compute_instance.bastion[0].name
    public_ipv4 = google_compute_instance.bastion[0].network_interface[0].access_config[0].nat_ip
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
  description = "Labels bounding direct provider teardown verification of machines and disks."
  value       = local.ownership_labels
  sensitive   = false
}

output "ownership_scope" {
  description = "Project and name prefix for verifying resources that cannot have labels."
  sensitive   = false
  value = {
    project_id  = var.project_id
    region      = var.region
    name_prefix = local.name_prefix
  }
}
