terraform {
  required_providers {
    hypercloud = {
      source = "softiron/hypercloud"
    }
  }
}

data "hypercloud_templates" "this" {
  name = var.template_name
}

resource "hypercloud_vm" "this" {
  name        = var.name
  template_id = one(data.hypercloud_templates.this.templates).id

  vcpu      = var.vcpu
  memory_mb = var.memory_mb

  desired_power_state = "running"

  context = merge(
    var.ssh_public_key == null ? {} : { SSH_PUBLIC_KEY = var.ssh_public_key },
    { SET_HOSTNAME = var.name },
    var.extra_context,
  )

  dynamic "network" {
    for_each = var.network_id == null ? [] : [var.network_id]
    content {
      network_id      = network.value
      security_groups = var.security_group_ids
    }
  }

  timeouts {
    create = var.create_timeout
    delete = "10m"
  }
}
