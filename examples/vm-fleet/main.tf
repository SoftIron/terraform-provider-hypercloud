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

# for_each over a MAP keyed by stable, human-chosen names — not count over a
# list. With count/list-indexes, removing vm 0 renumbers every later VM and
# Terraform replaces machines that did not change. With map keys, removing
# "cache" touches only "cache".
resource "hypercloud_vm" "fleet" {
  for_each = var.fleet

  name        = "${var.name_prefix}-${each.key}"
  template_id = local.template_id

  vcpu      = each.value.vcpu
  memory_mb = each.value.memory_mb

  desired_power_state = "running"

  context = {
    SET_HOSTNAME = "${var.name_prefix}-${each.key}"
    FLEET_MEMBER = each.key
  }

  timeouts {
    create = "20m"
    delete = "10m"
  }
}
