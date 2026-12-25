# No machine has a service account, so a process on it, or a pod, gets no Google
# Cloud permission from the metadata server.
resource "google_compute_instance" "control_plane" {
  count        = var.control_plane_count
  name         = "${local.name_prefix}-control-${format("%02d", count.index + 1)}"
  description  = local.ownership_description
  zone         = var.zones[count.index % length(var.zones)]
  machine_type = var.machine_type
  tags         = [local.node_tag]
  labels       = merge(local.ownership_labels, { role = "control-plane" })
  metadata     = local.instance_metadata

  boot_disk {
    auto_delete = true
    initialize_params {
      image  = local.images[local.node_architecture]
      size   = var.boot_disk_size_gb
      type   = var.boot_disk_type
      labels = local.ownership_labels
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.nodes.id
  }

  dynamic "shielded_instance_config" {
    for_each = local.node_architecture == "amd64" ? [true] : []
    content {
      enable_secure_boot          = true
      enable_vtpm                 = true
      enable_integrity_monitoring = true
    }
  }

  # Installing packages needs the outbound NAT.
  depends_on = [google_compute_router_nat.egress]
}

resource "google_compute_instance" "worker" {
  count        = var.worker_count
  name         = "${local.name_prefix}-worker-${format("%02d", count.index + 1)}"
  description  = local.ownership_description
  zone         = var.zones[count.index % length(var.zones)]
  machine_type = var.machine_type
  tags         = [local.node_tag]
  labels       = merge(local.ownership_labels, { role = "worker" })
  metadata     = local.instance_metadata

  boot_disk {
    auto_delete = true
    initialize_params {
      image  = local.images[local.node_architecture]
      size   = var.boot_disk_size_gb
      type   = var.boot_disk_type
      labels = local.ownership_labels
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.nodes.id
  }

  dynamic "shielded_instance_config" {
    for_each = local.node_architecture == "amd64" ? [true] : []
    content {
      enable_secure_boot          = true
      enable_vtpm                 = true
      enable_integrity_monitoring = true
    }
  }

  # Installing packages needs the outbound NAT.
  depends_on = [google_compute_router_nat.egress]
}

resource "google_compute_instance" "bastion" {
  count        = var.enable_temporary_bastion ? 1 : 0
  name         = "${local.name_prefix}-temporary-bastion"
  description  = local.ownership_description
  zone         = var.zones[0]
  machine_type = var.bastion_machine_type
  tags         = [local.bastion_tag]
  labels       = merge(local.ownership_labels, { role = "bastion", temporary = "true" })
  metadata     = local.instance_metadata

  boot_disk {
    auto_delete = true
    initialize_params {
      image  = local.images[local.bastion_architecture]
      size   = 20
      type   = can(regex("^[cn]4", var.bastion_machine_type)) ? "hyperdisk-balanced" : "pd-balanced"
      labels = local.ownership_labels
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.nodes.id

    # The only public address of this template.
    access_config {}
  }

  dynamic "shielded_instance_config" {
    for_each = local.bastion_architecture == "amd64" ? [true] : []
    content {
      enable_secure_boot          = true
      enable_vtpm                 = true
      enable_integrity_monitoring = true
    }
  }
}
