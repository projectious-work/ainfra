# Google Cloud denies all other inbound traffic to this network.
resource "google_compute_firewall" "nodes" {
  name          = "${local.name_prefix}-nodes"
  description   = "Private SSH, etcd, Kubernetes API, kubelet, and Flannel VXLAN. ${local.ownership_description}"
  network       = google_compute_network.private.id
  direction     = "INGRESS"
  source_ranges = [var.private_cidr]
  target_tags   = [local.node_tag]

  allow {
    protocol = "icmp"
  }

  allow {
    protocol = "tcp"
    ports    = ["22", "2379-2380", "6443", "10250"]
  }

  allow {
    protocol = "udp"
    ports    = ["8472"]
  }
}

resource "google_compute_firewall" "bastion" {
  count         = var.enable_temporary_bastion ? 1 : 0
  name          = "${local.name_prefix}-temporary-bastion"
  description   = "Temporary operator SSH ingress. ${local.ownership_description} temporary=true"
  network       = google_compute_network.private.id
  direction     = "INGRESS"
  source_ranges = var.bastion_admin_cidrs
  target_tags   = [local.bastion_tag]

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }
}
