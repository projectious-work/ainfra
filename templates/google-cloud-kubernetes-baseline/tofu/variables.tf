variable "environment" {
  description = "Lowercase deployment name used in resource names and ownership labels."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,30}$", var.environment))
    error_message = "environment must be a lowercase DNS-style name of 2-31 characters."
  }
}

variable "project_id" {
  description = "Existing Google Cloud project that receives every resource."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{4,28}[a-z0-9]$", var.project_id))
    error_message = "project_id must be a Google Cloud project ID of 6-30 characters."
  }
}

variable "region" {
  description = "Google Cloud region of the private network and the outbound NAT."
  type        = string
  default     = "europe-west3"

  validation {
    condition     = can(regex("^[a-z]+-[a-z]+[0-9]+$", var.region))
    error_message = "region must be a Google Cloud region such as europe-west3."
  }
}

variable "zones" {
  description = "Zones of the region. Servers are distributed over them in this order."
  type        = list(string)
  default     = ["europe-west3-a", "europe-west3-b", "europe-west3-c"]

  validation {
    condition = length(var.zones) > 0 && length(distinct(var.zones)) == length(var.zones) && alltrue([
      for zone in var.zones : can(regex("^${var.region}-[a-z]$", zone))
    ])
    error_message = "zones must list one or more different zones of the selected region."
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

variable "image" {
  description = "Supported image family of the project debian-cloud."
  type        = string
  default     = "debian-13"

  validation {
    condition     = var.image == "debian-13"
    error_message = "the only supported image is debian-13."
  }
}

variable "machine_type" {
  description = "Compute Engine machine type for cluster nodes."
  type        = string
  default     = "e2-medium"

  validation {
    condition     = can(regex("^[a-z][a-z0-9]*-[a-z0-9-]+$", var.machine_type)) && !can(regex("^(a|ct|g)[0-9]", var.machine_type))
    error_message = "machine_type must be a Compute Engine machine type without accelerators."
  }
}

variable "bastion_machine_type" {
  description = "Compute Engine machine type for the temporary bastion."
  type        = string
  default     = "e2-small"

  validation {
    condition     = can(regex("^[a-z][a-z0-9]*-[a-z0-9-]+$", var.bastion_machine_type)) && !can(regex("^(a|ct|g)[0-9]", var.bastion_machine_type))
    error_message = "bastion_machine_type must be a Compute Engine machine type without accelerators."
  }
}

variable "boot_disk_type" {
  description = "Disk type of the cluster nodes."
  type        = string
  default     = "pd-balanced"

  validation {
    condition     = contains(["pd-balanced", "pd-ssd", "hyperdisk-balanced"], var.boot_disk_type)
    error_message = "boot_disk_type must be pd-balanced, pd-ssd, or hyperdisk-balanced."
  }

  validation {
    condition     = !can(regex("^[cn]4", var.machine_type)) || var.boot_disk_type == "hyperdisk-balanced"
    error_message = "C4 and N4 machine types, including C4A and N4A, need hyperdisk-balanced."
  }
}

variable "boot_disk_size_gb" {
  description = "Disk size of each cluster node in GB."
  type        = number
  default     = 40

  validation {
    condition     = var.boot_disk_size_gb >= 20 && var.boot_disk_size_gb <= 1000 && floor(var.boot_disk_size_gb) == var.boot_disk_size_gb
    error_message = "boot_disk_size_gb must be an integer from 20 through 1000."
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
    ) && try(cidrhost(var.private_cidr, 0) == split("/", var.private_cidr)[0], false)
    error_message = "private_cidr must be an RFC1918 IPv4 network address between /16 and /24."
  }
}

variable "admin_ssh_public_keys" {
  description = "Operator-supplied Ed25519 public keys; private keys are never generated."
  type        = list(string)

  validation {
    condition = length(var.admin_ssh_public_keys) > 0 && alltrue([
      for key in var.admin_ssh_public_keys :
      can(regex("^ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI[A-Za-z0-9+/]{43}( [^\r\n]*)?$", key)) ||
      can(regex("^sk-ssh-ed25519@openssh\\.com AAAAGnNrLXNzaC1lZDI1NTE5QG9wZW5zc2guY29tAAAAI[A-Za-z0-9+/]{43,}={0,2}( [^\r\n]*)?$", key))
    ])
    error_message = "at least one Ed25519 public key is required, each on a single line."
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
      try(tonumber(split("/", cidr)[1]) >= 24 && cidrhost(cidr, 0) == split("/", cidr)[0], false)
    ])
    error_message = "bastion_admin_cidrs must be IPv4 network addresses of /24 or narrower."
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
    condition = length(var.tunnel_hostname) <= 253 && alltrue([
      for label in split(".", var.tunnel_hostname) : can(regex("^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$", label))
    ])
    error_message = "tunnel_hostname must be a DNS hostname."
  }
}
