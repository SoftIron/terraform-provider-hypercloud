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

locals {
  template_id = one(data.hypercloud_templates.base.templates).id
}

# --- Shared network for the whole stack ---------------------------------------

resource "hypercloud_network" "stack" {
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

# --- Tiered security groups -----------------------------------------------------

# Web tier: HTTP/HTTPS from anywhere, SSH for operators.
resource "hypercloud_security_group" "web" {
  name = "${var.name_prefix}-web-sg"

  template = <<-EOT
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "80,443" ]
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "22" ]
    RULE = [ PROTOCOL = "ICMP", RULE_TYPE = "inbound" ]
  EOT
}

# App tier: application port only from the stack's own network, plus SSH.
resource "hypercloud_security_group" "app" {
  name = "${var.name_prefix}-app-sg"

  template = <<-EOT
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "${var.app_port}", NETWORK_ID = "${hypercloud_network.stack.id}" ]
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "22" ]
    RULE = [ PROTOCOL = "ICMP", RULE_TYPE = "inbound" ]
  EOT
}

# --- VMs -------------------------------------------------------------------------

resource "hypercloud_vm" "web" {
  name        = "${var.name_prefix}-web"
  template_id = local.template_id

  vcpu      = var.web_vcpu
  memory_mb = var.web_memory_mb

  desired_power_state = "running"

  context = {
    SET_HOSTNAME   = "${var.name_prefix}-web"
    SSH_PUBLIC_KEY = var.ssh_public_key
  }

  network {
    network_id      = hypercloud_network.stack.id
    security_groups = [hypercloud_security_group.web.id]
  }

  timeouts {
    create = "20m"
    delete = "10m"
  }
}

resource "hypercloud_vm" "app" {
  name        = "${var.name_prefix}-app"
  template_id = local.template_id

  vcpu      = var.app_vcpu
  memory_mb = var.app_memory_mb

  desired_power_state = "running"

  context = {
    SET_HOSTNAME   = "${var.name_prefix}-app"
    SSH_PUBLIC_KEY = var.ssh_public_key
  }

  network {
    network_id      = hypercloud_network.stack.id
    security_groups = [hypercloud_security_group.app.id]
  }

  timeouts {
    create = "20m"
    delete = "10m"
  }
}
