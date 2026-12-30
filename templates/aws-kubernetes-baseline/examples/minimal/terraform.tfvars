environment        = "replace-phase14"
account_id         = "REPLACE_WITH_12_DIGIT_ACCOUNT_ID"
region             = "eu-central-1"
availability_zones = ["eu-central-1a", "eu-central-1b", "eu-central-1c"]
image_id           = "REPLACE_WITH_DEBIAN_13_IMAGE_ID"

control_plane_count = 3
worker_count        = 0
server_type         = "t3.medium"

admin_ssh_public_keys = [
  "ssh-ed25519 REPLACE_WITH_OPERATOR_PUBLIC_KEY phase14-example",
]

private_cidr             = "10.42.0.0/16"
tunnel_hostname          = "k3s-admin.example.invalid"
enable_temporary_bastion = false
bastion_admin_cidrs      = []
