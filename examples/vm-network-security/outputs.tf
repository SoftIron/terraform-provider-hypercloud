output "network_id" {
  description = "ID of the managed network."
  value       = hypercloud_network.app.id
}

output "security_group_id" {
  description = "ID of the managed security group."
  value       = hypercloud_security_group.app.id
}

output "vm" {
  description = "The deployed VM."
  value = {
    id    = hypercloud_vm.app.id
    state = hypercloud_vm.app.state_name
    ips   = hypercloud_vm.app.ip_addresses
  }
}
