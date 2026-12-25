output "ainfra_inventory" {
  description = "Secret-free inventory and deployment target using private management addresses."
  sensitive   = false
  value = {
    schema_version = "2"
    hosts = merge(
      {
        for server in aws_instance.control_plane : server.tags["Name"] => {
          groups = ["k3s_cluster", "k3s_servers"]
          connection = {
            type    = "ssh"
            address = server.private_ip
            user    = "ainfra"
            port    = 22
          }
        }
      },
      {
        for server in aws_instance.worker : server.tags["Name"] => {
          groups = ["k3s_agents", "k3s_cluster"]
          connection = {
            type    = "ssh"
            address = server.private_ip
            user    = "ainfra"
            port    = 22
          }
        }
      },
    )
    targets = {
      cluster = {
        capabilities = ["kubernetes"]
        # Every server has the same image and runs workloads.
        platforms = [{
          os           = "linux"
          architecture = contains(local.image_architectures, "arm64") ? "arm64" : "amd64"
        }]
        endpoints = [{
          protocol   = "kubernetes"
          network    = "private"
          address    = aws_instance.control_plane[0].private_ip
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
    name        = aws_instance.bastion[0].tags["Name"]
    public_ipv4 = aws_instance.bastion[0].public_ip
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
