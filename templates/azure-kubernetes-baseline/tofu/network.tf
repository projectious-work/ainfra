resource "azurerm_resource_group" "cluster" {
  name     = local.name_prefix
  location = var.location
  tags     = local.ownership_tags
}

resource "azurerm_virtual_network" "private" {
  name                = "${local.name_prefix}-private"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  address_space       = [var.private_cidr]
  tags                = local.ownership_tags
}

resource "azurerm_subnet" "nodes" {
  name                            = "${local.name_prefix}-nodes"
  resource_group_name             = azurerm_resource_group.cluster.name
  virtual_network_name            = azurerm_virtual_network.private.name
  address_prefixes                = [var.private_cidr]
  default_outbound_access_enabled = false
}

# Nodes have no public address. They reach package mirrors and the tunnel
# through this gateway, which accepts no connection from outside.
resource "azurerm_public_ip" "outbound" {
  name                = "${local.name_prefix}-outbound"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  allocation_method   = "Static"
  sku                 = "StandardV2"
  tags                = local.ownership_tags
}

resource "azurerm_nat_gateway" "outbound" {
  name                = "${local.name_prefix}-outbound"
  resource_group_name = azurerm_resource_group.cluster.name
  location            = azurerm_resource_group.cluster.location
  sku_name            = "StandardV2"
  tags                = local.ownership_tags
}

resource "azurerm_nat_gateway_public_ip_association" "outbound" {
  nat_gateway_id       = azurerm_nat_gateway.outbound.id
  public_ip_address_id = azurerm_public_ip.outbound.id
}

resource "azurerm_subnet_nat_gateway_association" "nodes" {
  subnet_id      = azurerm_subnet.nodes.id
  nat_gateway_id = azurerm_nat_gateway.outbound.id

  depends_on = [azurerm_nat_gateway_public_ip_association.outbound]
}
