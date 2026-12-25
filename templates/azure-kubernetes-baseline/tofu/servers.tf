resource "azurerm_network_interface" "control_plane" {
  count               = var.control_plane_count
  name                = "${local.name_prefix}-control-${format("%02d", count.index + 1)}"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  tags                = merge(local.ownership_tags, { role = "control-plane" })

  ip_configuration {
    name                          = "private"
    subnet_id                     = azurerm_subnet.nodes.id
    private_ip_address_allocation = "Dynamic"
  }
}

resource "azurerm_network_interface_security_group_association" "control_plane" {
  count                     = var.control_plane_count
  network_interface_id      = azurerm_network_interface.control_plane[count.index].id
  network_security_group_id = azurerm_network_security_group.nodes.id
}

resource "azurerm_linux_virtual_machine" "control_plane" {
  count                           = var.control_plane_count
  name                            = "${local.name_prefix}-control-${format("%02d", count.index + 1)}"
  resource_group_name             = azurerm_resource_group.cluster.name
  location                        = azurerm_resource_group.cluster.location
  zone                            = var.zones[count.index % length(var.zones)]
  size                            = var.server_type
  network_interface_ids           = [azurerm_network_interface.control_plane[count.index].id]
  admin_username                  = "ainfra"
  disable_password_authentication = true
  allow_extension_operations      = false
  custom_data                     = local.cloud_config
  tags                            = merge(local.ownership_tags, { role = "control-plane" })

  dynamic "admin_ssh_key" {
    for_each = toset(var.admin_ssh_public_keys)
    content {
      username   = "ainfra"
      public_key = admin_ssh_key.value
    }
  }

  os_disk {
    name                 = "${local.name_prefix}-control-${format("%02d", count.index + 1)}"
    caching              = "ReadWrite"
    storage_account_type = "Premium_LRS"
  }

  source_image_reference {
    publisher = "Debian"
    offer     = var.image
    sku       = local.image_skus[local.architectures[var.server_type]]
    version   = var.image_version
  }

  # The boot log shows the host key fingerprints for an independent check.
  boot_diagnostics {}

  # Boot only with a closed firewall and with a route to the package mirrors.
  depends_on = [
    azurerm_network_interface_security_group_association.control_plane,
    azurerm_subnet_nat_gateway_association.nodes,
  ]
}

resource "azurerm_network_interface" "worker" {
  count               = var.worker_count
  name                = "${local.name_prefix}-worker-${format("%02d", count.index + 1)}"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  tags                = merge(local.ownership_tags, { role = "worker" })

  ip_configuration {
    name                          = "private"
    subnet_id                     = azurerm_subnet.nodes.id
    private_ip_address_allocation = "Dynamic"
  }
}

resource "azurerm_network_interface_security_group_association" "worker" {
  count                     = var.worker_count
  network_interface_id      = azurerm_network_interface.worker[count.index].id
  network_security_group_id = azurerm_network_security_group.nodes.id
}

resource "azurerm_linux_virtual_machine" "worker" {
  count                           = var.worker_count
  name                            = "${local.name_prefix}-worker-${format("%02d", count.index + 1)}"
  resource_group_name             = azurerm_resource_group.cluster.name
  location                        = azurerm_resource_group.cluster.location
  zone                            = var.zones[count.index % length(var.zones)]
  size                            = var.server_type
  network_interface_ids           = [azurerm_network_interface.worker[count.index].id]
  admin_username                  = "ainfra"
  disable_password_authentication = true
  allow_extension_operations      = false
  custom_data                     = local.cloud_config
  tags                            = merge(local.ownership_tags, { role = "worker" })

  dynamic "admin_ssh_key" {
    for_each = toset(var.admin_ssh_public_keys)
    content {
      username   = "ainfra"
      public_key = admin_ssh_key.value
    }
  }

  os_disk {
    name                 = "${local.name_prefix}-worker-${format("%02d", count.index + 1)}"
    caching              = "ReadWrite"
    storage_account_type = "Premium_LRS"
  }

  source_image_reference {
    publisher = "Debian"
    offer     = var.image
    sku       = local.image_skus[local.architectures[var.server_type]]
    version   = var.image_version
  }

  # The boot log shows the host key fingerprints for an independent check.
  boot_diagnostics {}

  # Boot only with a closed firewall and with a route to the package mirrors.
  depends_on = [
    azurerm_network_interface_security_group_association.worker,
    azurerm_subnet_nat_gateway_association.nodes,
  ]
}

resource "azurerm_public_ip" "bastion" {
  count               = var.enable_temporary_bastion ? 1 : 0
  name                = "${local.name_prefix}-temporary-bastion"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  allocation_method   = "Static"
  sku                 = "Standard"
  tags                = merge(local.ownership_tags, { role = "bastion", temporary = "true" })
}

resource "azurerm_network_interface" "bastion" {
  count               = var.enable_temporary_bastion ? 1 : 0
  name                = "${local.name_prefix}-temporary-bastion"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  tags                = merge(local.ownership_tags, { role = "bastion", temporary = "true" })

  ip_configuration {
    name                          = "private"
    subnet_id                     = azurerm_subnet.nodes.id
    private_ip_address_allocation = "Dynamic"
    public_ip_address_id          = azurerm_public_ip.bastion[0].id
  }
}

resource "azurerm_network_interface_security_group_association" "bastion" {
  count                     = var.enable_temporary_bastion ? 1 : 0
  network_interface_id      = azurerm_network_interface.bastion[count.index].id
  network_security_group_id = azurerm_network_security_group.bastion[0].id
}

resource "azurerm_linux_virtual_machine" "bastion" {
  count                           = var.enable_temporary_bastion ? 1 : 0
  name                            = "${local.name_prefix}-temporary-bastion"
  resource_group_name             = azurerm_resource_group.cluster.name
  location                        = azurerm_resource_group.cluster.location
  size                            = var.bastion_server_type
  network_interface_ids           = [azurerm_network_interface.bastion[count.index].id]
  admin_username                  = "ainfra"
  disable_password_authentication = true
  allow_extension_operations      = false
  custom_data                     = local.cloud_config
  tags                            = merge(local.ownership_tags, { role = "bastion", temporary = "true" })

  dynamic "admin_ssh_key" {
    for_each = toset(var.admin_ssh_public_keys)
    content {
      username   = "ainfra"
      public_key = admin_ssh_key.value
    }
  }

  os_disk {
    name                 = "${local.name_prefix}-temporary-bastion"
    caching              = "ReadWrite"
    storage_account_type = "Premium_LRS"
  }

  source_image_reference {
    publisher = "Debian"
    offer     = var.image
    sku       = local.image_skus[local.architectures[var.bastion_server_type]]
    version   = var.image_version
  }

  # The boot log shows the host key fingerprints for an independent check.
  boot_diagnostics {}

  # Boot only with a closed firewall and with a route to the package mirrors.
  depends_on = [
    azurerm_network_interface_security_group_association.bastion,
    azurerm_subnet_nat_gateway_association.nodes,
  ]
}
