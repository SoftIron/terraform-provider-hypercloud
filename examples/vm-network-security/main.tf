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

# --- Managed network ----------------------------------------------------------
# A bridged network with one IPv4 address range. Adjust VN_MAD/BRIDGE/AR to
# your site's wiring; ask your platform administrator which bridge to use.
resource "hypercloud_network" "app" {
  name       = "${var.name_prefix}-net"
  cluster_id = var.cluster_id

  template = <<-EOT
    VN_MAD = "bridge"
    BRIDGE = "${var.bridge}"
    AR = [ TYPE = "IP4", IP = "${var.network_start_ip}", SIZE = "${var.network_size}" ]
  EOT

  timeouts {
    delete = "10m"
  }
}

# --- Managed security group ----------------------------------------------------
# SSH + HTTPS in, ping allowed. Rule changes are committed to member VMs as
# part of the apply; if propagation fails the apply fails.
resource "hypercloud_security_group" "app" {
  name = "${var.name_prefix}-sg"

  template = <<-EOT
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "22" ]
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "443" ]
    RULE = [ PROTOCOL = "ICMP", RULE_TYPE = "inbound" ]
  EOT
}

# --- VM wired to both ----------------------------------------------------------
# The NIC references the managed network and security group by ID, which gives
# Terraform the dependency graph: create net/sg -> VM; destroy VM -> net/sg.
resource "hypercloud_vm" "app" {
  name        = "${var.name_prefix}-vm"
  template_id = one(data.hypercloud_templates.base.templates).id

  vcpu      = var.vcpu
  memory_mb = var.memory_mb

  desired_power_state = "running"

  network {
    network_id      = hypercloud_network.app.id
    security_groups = [hypercloud_security_group.app.id]
  }

  timeouts {
    create = "20m"
    delete = "10m"
  }
}
