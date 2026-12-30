environment = "replace-me"
project_id  = "replace-with-project-id"
region      = "europe-west3"
zones       = ["europe-west3-a", "europe-west3-b", "europe-west3-c"]

control_plane_count = 3
worker_count        = 0
machine_type        = "e2-medium"

admin_ssh_public_keys = [
  "ssh-ed25519 REPLACE_WITH_OPERATOR_PUBLIC_KEY example",
]

private_cidr             = "10.42.0.0/16"
tunnel_hostname          = "k3s-admin.example.invalid"
enable_temporary_bastion = false
bastion_admin_cidrs      = []
