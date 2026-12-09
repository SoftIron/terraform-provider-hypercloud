terraform {
  required_providers {
    hypercloud = {
      source  = "softiron/hypercloud"
      version = "~> 0.1"
    }
  }
}

# Credentials come from HYPERCLOUD_* environment variables.
provider "hypercloud" {}

data "hypercloud_templates" "base" {
  name = var.template_name
}

# Resolve the owning group by name. Unlike the collection data sources, this
# one errors if the name matches zero or more than one group, so a typo fails
# the plan instead of silently leaving the VMs ungrouped.
data "hypercloud_group" "owner" {
  count = var.group_name == null ? 0 : 1
  name  = var.group_name
}

# --- Existing networks --------------------------------------------------------
# Two pre-existing networks this configuration does not own: a public network
# and a separate replication network. `template_json` exposes the free-form
# template body, which is where a network's addressing attributes live —
# they are not typed fields on the data source.
data "hypercloud_networks" "public" {
  name = var.public_network_name
}

data "hypercloud_networks" "replication" {
  name = var.replication_network_name
}

locals {
  public_network      = one(data.hypercloud_networks.public.networks)
  replication_network = one(data.hypercloud_networks.replication.networks)

  # jsondecode() turns the template body into a map. Keys are whatever the
  # network actually defines, so index defensively if a network may omit them.
  public_template = jsondecode(local.public_network.template_json)
  gateway         = local.public_template["GATEWAY"]
  network_mask    = local.public_template["NETWORK_MASK"]
}

resource "hypercloud_security_group" "storage" {
  name = "${var.name_prefix}-sg"

  template = <<-EOT
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "22" ]
    RULE = [ PROTOCOL = "ICMP", RULE_TYPE = "inbound" ]
  EOT
}

# --- Storage nodes ------------------------------------------------------------
# Each node has two NICs (public + replication) and a boot disk plus a set of
# data disks. Both block lists are matched to the template positionally, so
# their declared order is significant and must stay stable.
resource "hypercloud_vm" "node" {
  for_each = toset([for i in range(var.node_count) : format("%02d", i)])

  name        = "${var.name_prefix}-${each.key}"
  template_id = one(data.hypercloud_templates.base.templates).id

  vcpu      = var.vcpu
  memory_mb = var.memory_mb

  # Public NIC first: `nics` is reported in template order, and the outputs
  # below select by network_id rather than relying on that order.
  network {
    network_id      = local.public_network.id
    model           = "virtio"
    virtio_queues   = var.virtio_queues
    security_groups = [hypercloud_security_group.storage.id]
  }

  network {
    network_id      = local.replication_network.id
    model           = "virtio"
    virtio_queues   = var.virtio_queues
    security_groups = [hypercloud_security_group.storage.id]
  }

  # Boot disk, then one data disk per index. `disk` blocks describe the whole
  # disk list, so `disk_size_mb` is not used here.
  disk {
    size_mb = var.boot_disk_mb
  }

  dynamic "disk" {
    for_each = range(var.data_disk_count)
    content {
      image_id   = var.data_disk_image_id
      dev_prefix = "sd"
    }
  }

  group_id    = one(data.hypercloud_group.owner[*].id)
  permissions = var.permissions

  context = {
    SSH_PUBLIC_KEY = var.ssh_public_key
    NETWORK        = "YES"
    SET_HOSTNAME   = "${var.name_prefix}-${each.key}"
  }

  desired_power_state = "running"

  timeouts {
    create = "20m"
    delete = "10m"
  }
}
