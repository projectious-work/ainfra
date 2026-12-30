variable "environment" {
  description = "Lowercase deployment name used in resource names and ownership tags."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,30}$", var.environment))
    error_message = "environment must be a lowercase DNS-style name of 2-31 characters."
  }
}

variable "account_id" {
  description = "AWS account that may be changed. Credentials of another account are refused."
  type        = string

  validation {
    condition     = can(regex("^[0-9]{12}$", var.account_id))
    error_message = "account_id must have 12 digits."
  }
}

variable "region" {
  description = "AWS region for all resources."
  type        = string
  default     = "eu-central-1"

  validation {
    condition     = can(regex("^[a-z]{2}(-[a-z]+)+-[0-9]$", var.region))
    error_message = "region must be an AWS region name such as eu-central-1."
  }
}

variable "availability_zones" {
  description = "One to three zones of the region. Nodes are distributed over them in this order."
  type        = list(string)
  default     = ["eu-central-1a", "eu-central-1b", "eu-central-1c"]

  validation {
    condition = (
      contains([1, 2, 3], length(var.availability_zones)) &&
      length(distinct(var.availability_zones)) == length(var.availability_zones)
    )
    error_message = "availability_zones must name one to three different zones."
  }

  validation {
    condition = alltrue([
      for zone in var.availability_zones : can(regex("^${var.region}[a-z]$", zone))
    ])
    error_message = "every availability zone must belong to region."
  }
}

variable "control_plane_count" {
  description = "Odd number of K3s server nodes."
  type        = number
  default     = 3

  validation {
    condition     = contains([1, 3, 5], var.control_plane_count)
    error_message = "control_plane_count must be 1, 3, or 5."
  }
}

variable "worker_count" {
  description = "Optional K3s agent node count."
  type        = number
  default     = 0

  validation {
    condition     = var.worker_count >= 0 && var.worker_count <= 20 && floor(var.worker_count) == var.worker_count
    error_message = "worker_count must be an integer from 0 through 20."
  }
}

variable "image_id" {
  description = "Exact ID of an official Debian 13 image in the region."
  type        = string

  validation {
    condition     = can(regex("^ami-[0-9a-f]{8,17}$", var.image_id))
    error_message = "image_id must be an AMI ID."
  }
}

variable "server_type" {
  description = "EC2 instance type for cluster nodes."
  type        = string
  default     = "t3.medium"
}

variable "bastion_server_type" {
  description = "EC2 instance type for the temporary bastion."
  type        = string
  default     = "t3.micro"
}

variable "root_volume_size" {
  description = "Size of the encrypted root volume of each cluster node in GiB."
  type        = number
  default     = 40

  validation {
    condition     = var.root_volume_size >= 20 && var.root_volume_size <= 1000 && floor(var.root_volume_size) == var.root_volume_size
    error_message = "root_volume_size must be an integer from 20 through 1000."
  }
}

variable "private_cidr" {
  description = "RFC1918 private network, /16 through /24."
  type        = string
  default     = "10.42.0.0/16"

  validation {
    condition = can(cidrnetmask(var.private_cidr)) && can(
      regex("^(10\\.|192\\.168\\.|172\\.(1[6-9]|2[0-9]|3[01])\\.)", var.private_cidr)
      ) && tonumber(split("/", var.private_cidr)[1]) >= 16 && (
      tonumber(split("/", var.private_cidr)[1]) <= 24
    )
    error_message = "private_cidr must be RFC1918 IPv4 between /16 and /24."
  }
}

variable "admin_ssh_public_keys" {
  description = "Operator-supplied Ed25519 public keys; private keys are never generated."
  type        = list(string)

  validation {
    condition = length(var.admin_ssh_public_keys) > 0 && alltrue([
      for key in var.admin_ssh_public_keys :
      can(regex("^ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI[A-Za-z0-9+/]{43}( .*)?$", key)) ||
      can(regex("^sk-ssh-ed25519@openssh\\.com AAAAGnNrLXNzaC1lZDI1NTE5QG9wZW5zc2guY29tAAAAI[A-Za-z0-9+/]{43,}={0,2}( .*)?$", key))
    ])
    error_message = "at least one complete Ed25519 public key is required, and no other key."
  }
}

variable "enable_temporary_bastion" {
  description = "Create the temporary public SSH bastion. Disable it after tunnel verification."
  type        = bool
  default     = false
}

variable "bastion_admin_cidrs" {
  description = "Narrow source CIDRs permitted to reach the temporary bastion on TCP/22."
  type        = list(string)
  default     = []

  validation {
    condition = alltrue([
      for cidr in var.bastion_admin_cidrs : can(cidrnetmask(cidr)) &&
      try(tonumber(split("/", cidr)[1]) >= 24, false)
    ])
    error_message = "bastion_admin_cidrs must be IPv4 /24 or narrower; the network has no IPv6."
  }

  validation {
    condition     = !var.enable_temporary_bastion || length(var.bastion_admin_cidrs) > 0
    error_message = "enable_temporary_bastion requires at least one narrow admin CIDR."
  }
}

variable "tunnel_hostname" {
  description = "Externally managed Cloudflare Tunnel hostname used after bastion removal."
  type        = string

  validation {
    condition     = length(var.tunnel_hostname) <= 253 && can(regex("^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\\.)+[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$", var.tunnel_hostname))
    error_message = "tunnel_hostname must be a DNS hostname."
  }
}
