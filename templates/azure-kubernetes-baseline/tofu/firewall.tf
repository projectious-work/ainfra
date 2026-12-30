resource "azurerm_network_security_group" "nodes" {
  name                = "${local.name_prefix}-nodes"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  tags                = local.ownership_tags

  security_rule {
    name                       = "private-icmp"
    description                = "Private-network diagnostics only"
    priority                   = 100
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Icmp"
    source_address_prefix      = var.private_cidr
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "*"
  }

  security_rule {
    name                       = "private-ssh"
    description                = "Private SSH management"
    priority                   = 110
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Tcp"
    source_address_prefix      = var.private_cidr
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "22"
  }

  security_rule {
    name                       = "private-etcd"
    description                = "Private K3s etcd peer and client traffic"
    priority                   = 120
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Tcp"
    source_address_prefix      = var.private_cidr
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "2379-2380"
  }

  security_rule {
    name                       = "private-kubernetes-api"
    description                = "Private Kubernetes API traffic"
    priority                   = 130
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Tcp"
    source_address_prefix      = var.private_cidr
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "6443"
  }

  security_rule {
    name                       = "private-kubelet"
    description                = "Private kubelet traffic"
    priority                   = 140
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Tcp"
    source_address_prefix      = var.private_cidr
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "10250"
  }

  security_rule {
    name                       = "private-flannel"
    description                = "Private Flannel VXLAN traffic"
    priority                   = 150
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Udp"
    source_address_prefix      = var.private_cidr
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "8472"
  }

  # Azure adds rules that allow everything inside the virtual network and from
  # load balancer probes. This rule comes before them.
  security_rule {
    name                       = "deny-other-inbound"
    description                = "Replaces the permissive Azure defaults"
    priority                   = 4096
    direction                  = "Inbound"
    access                     = "Deny"
    protocol                   = "*"
    source_address_prefix      = "*"
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "*"
  }
}

resource "azurerm_network_security_group" "bastion" {
  count               = var.enable_temporary_bastion ? 1 : 0
  name                = "${local.name_prefix}-temporary-bastion"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  tags                = merge(local.ownership_tags, { temporary = "true" })

  security_rule {
    name                       = "operator-ssh"
    description                = "Temporary operator SSH ingress"
    priority                   = 100
    direction                  = "Inbound"
    access                     = "Allow"
    protocol                   = "Tcp"
    source_address_prefixes    = var.bastion_admin_cidrs
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "22"
  }

  security_rule {
    name                       = "deny-other-inbound"
    description                = "Replaces the permissive Azure defaults"
    priority                   = 4096
    direction                  = "Inbound"
    access                     = "Deny"
    protocol                   = "*"
    source_address_prefix      = "*"
    source_port_range          = "*"
    destination_address_prefix = "*"
    destination_port_range     = "*"
  }
}
