variable "subscription_id" {
  description = "Azure subscription that owns the deployment. Not a secret."
  type        = string

  validation {
    condition     = can(regex("^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$", var.subscription_id))
    error_message = "subscription_id must be a lowercase UUID."
  }
}

variable "tenant_id" {
  description = "Microsoft Entra tenant of the service principal. Not a secret."
  type        = string

  validation {
    condition     = can(regex("^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$", var.tenant_id))
    error_message = "tenant_id must be a lowercase UUID."
  }
}

variable "client_id" {
  description = "Application ID of the service principal. Its secret is a credential slot."
  type        = string

  validation {
    condition     = can(regex("^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$", var.client_id))
    error_message = "client_id must be a lowercase UUID."
  }
}

variable "environment" {
  description = "Lowercase deployment name used in resource names and ownership labels."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,30}$", var.environment))
    error_message = "environment must be a lowercase DNS-style name of 2-31 characters."
  }
}

variable "location" {
  description = "Azure region with availability zones and StandardV2 NAT Gateway."
  type        = string
  default     = "germanywestcentral"

  validation {
    condition     = can(regex("^[a-z]+[0-9]?$", var.location))
    error_message = "location must be an Azure region name such as germanywestcentral."
  }
}

variable "zones" {
  description = "Availability zones over which nodes are distributed in order."
  type        = list(string)
  default     = ["1", "2", "3"]

  validation {
    condition = length(var.zones) > 0 && length(distinct(var.zones)) == length(var.zones) && alltrue([
      for zone in var.zones : contains(["1", "2", "3"], zone)
    ])
    error_message = "zones must be one or more distinct values of 1, 2, and 3."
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
  description = "Supported Debian offer in the Azure Marketplace."
  type        = string
  default     = "debian-13"

  validation {
    condition     = var.image == "debian-13"
    error_message = "the only supported image is debian-13."
  }
}

variable "image_version" {
  description = "Exact image version, or latest at the creation of each server."
  type        = string
  default     = "latest"

  validation {
    condition     = can(regex("^(latest|[0-9]+\\.[0-9]+\\.[0-9]+)$", var.image_version))
    error_message = "image_version must be latest or a version such as 0.20261201.2345."
  }
}

variable "server_type" {
  description = "Azure virtual machine size for cluster nodes, with premium storage."
  type        = string
  default     = "Standard_B2s_v2"

  validation {
    condition     = can(regex("^Standard_([A-Z]+[0-9]+(-[0-9]+)?[a-z]*s[a-z]*|[A-Z]+S[0-9]+(-[0-9]+)?)(_[A-Z]+[0-9]+)?(_v[0-9]+)?$", var.server_type))
    error_message = "server_type must be an Azure size with premium storage, such as Standard_B2s_v2."
  }
}

variable "bastion_server_type" {
  description = "Azure virtual machine size for the temporary bastion, with premium storage."
  type        = string
  default     = "Standard_B2s_v2"

  validation {
    condition     = can(regex("^Standard_([A-Z]+[0-9]+(-[0-9]+)?[a-z]*s[a-z]*|[A-Z]+S[0-9]+(-[0-9]+)?)(_[A-Z]+[0-9]+)?(_v[0-9]+)?$", var.bastion_server_type))
    error_message = "bastion_server_type must be an Azure size with premium storage, such as Standard_B2s_v2."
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
      can(regex("^ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI[A-Za-z0-9+/]{43}( [^\r\n]*)?$", key))
    ])
    error_message = "at least one complete ssh-ed25519 public key is required, each on a single line; Azure accepts no security-key type."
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
