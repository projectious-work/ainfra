subscription_id = "00000000-0000-0000-0000-000000000000"
tenant_id       = "00000000-0000-0000-0000-000000000000"
client_id       = "00000000-0000-0000-0000-000000000000"

environment = "replace-azure"
location    = "germanywestcentral"
zones       = ["1", "2", "3"]

control_plane_count = 3
worker_count        = 0
server_type         = "Standard_B2s_v2"

admin_ssh_public_keys = [
  "ssh-ed25519 REPLACE_WITH_OPERATOR_PUBLIC_KEY azure-example",
]

private_cidr             = "10.42.0.0/16"
tunnel_hostname          = "k3s-admin.example.invalid"
enable_temporary_bastion = false
bastion_admin_cidrs      = []
