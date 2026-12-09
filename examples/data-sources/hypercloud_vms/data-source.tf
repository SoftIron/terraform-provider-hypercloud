# List all running VMs (STATE 3 = ACTIVE).
data "hypercloud_vms" "running" {
  state = 3
}

output "running_vm_names" {
  value = [for vm in data.hypercloud_vms.running.vms : vm.name]
}

# Filter by name pattern.
data "hypercloud_vms" "web" {
  name_regex = "^web-"
}

output "web_vm_ips" {
  value = flatten([for vm in data.hypercloud_vms.web.vms : vm.ip_addresses])
}
