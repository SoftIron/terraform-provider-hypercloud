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

# --- Discover -----------------------------------------------------------------

# Template by regex: useful when names carry versions (ubuntu-22.04-v3, ...).
# We still fail the plan unless the choice is unambiguous.
data "hypercloud_templates" "candidates" {
  name_regex = var.template_name_regex
}

# Existing network by exact name.
data "hypercloud_networks" "target" {
  name = var.network_name
}

# Existing security group by exact name.
data "hypercloud_security_groups" "target" {
  name = var.security_group_name
}

locals {
  # one() fails the plan on zero or multiple matches. Names are not unique in
  # HyperCloud, so this guard is what stands between you and deploying onto
  # the wrong network. When duplicates are legitimate at your site, skip the
  # name lookup entirely and set the numeric ID in a variable instead — IDs
  # are always unambiguous.
  template  = one(data.hypercloud_templates.candidates.templates)
  network   = one(data.hypercloud_networks.target.networks)
  sec_group = one(data.hypercloud_security_groups.target.security_groups)
}

# --- Deploy from the selected IDs ----------------------------------------------

resource "hypercloud_vm" "this" {
  name        = var.vm_name
  template_id = local.template.id

  vcpu      = var.vcpu
  memory_mb = var.memory_mb

  desired_power_state = "running"

  network {
    network_id      = local.network.id
    security_groups = [local.sec_group.id]
  }

  timeouts {
    create = "20m"
    delete = "10m"
  }
}
