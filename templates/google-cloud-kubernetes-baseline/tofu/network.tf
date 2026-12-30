resource "google_compute_network" "private" {
  name                    = "${local.name_prefix}-private"
  description             = local.ownership_description
  auto_create_subnetworks = false
  routing_mode            = "REGIONAL"
}

resource "google_compute_subnetwork" "nodes" {
  name          = "${local.name_prefix}-nodes"
  description   = local.ownership_description
  region        = var.region
  network       = google_compute_network.private.id
  ip_cidr_range = var.private_cidr
}

# Nodes have no public address. They open outbound connections through NAT.
resource "google_compute_router" "egress" {
  name        = "${local.name_prefix}-egress"
  description = local.ownership_description
  region      = var.region
  network     = google_compute_network.private.id
}

resource "google_compute_router_nat" "egress" {
  name                               = "${local.name_prefix}-egress"
  region                             = var.region
  router                             = google_compute_router.egress.name
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "LIST_OF_SUBNETWORKS"

  # The default of 64 ports is too small for a node that pulls images.
  enable_dynamic_port_allocation      = true
  enable_endpoint_independent_mapping = false
  min_ports_per_vm                    = 256
  max_ports_per_vm                    = 8192

  subnetwork {
    name                    = google_compute_subnetwork.nodes.id
    source_ip_ranges_to_nat = ["PRIMARY_IP_RANGE"]
  }

  log_config {
    enable = true
    filter = "ERRORS_ONLY"
  }
}
