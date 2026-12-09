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

# Resolve the template by exact name. one() fails the plan when the name
# matches zero or several templates, so you never deploy from the wrong one.
data "hypercloud_templates" "base" {
  name = var.template_name
}

locals {
  template_id = one(data.hypercloud_templates.base.templates).id
}

resource "hypercloud_vm" "this" {
  name        = var.vm_name
  template_id = local.template_id

  vcpu      = var.vcpu
  memory_mb = var.memory_mb

  # Ensure the VM is powered on once created (and reconcile if someone powers
  # it off outside Terraform).
  desired_power_state = "running"

  timeouts {
    create = "20m"
    delete = "10m"
  }
}
