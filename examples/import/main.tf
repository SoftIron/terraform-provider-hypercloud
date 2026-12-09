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

# The resource block must exist BEFORE running terraform import. Keep it
# minimal: name + template_id for a VM. The provider recovers template_id and
# the boolean defaults from the real VM during import, so a matching minimal
# block plans clean afterwards.
#
# Deliberately absent: vcpu, memory_mb, context, network, ... — those are
# write-only inputs the API does not echo back; setting them on an imported
# VM makes the plan propose REPLACEMENT. See the README.
resource "hypercloud_vm" "adopted" {
  name        = var.vm_name
  template_id = var.template_id

  # Optional, in-place manageable:
  # desired_power_state = "running"
}

output "adopted_vm" {
  value = {
    id    = hypercloud_vm.adopted.id
    state = hypercloud_vm.adopted.state_name
    ips   = hypercloud_vm.adopted.ip_addresses
  }
}
