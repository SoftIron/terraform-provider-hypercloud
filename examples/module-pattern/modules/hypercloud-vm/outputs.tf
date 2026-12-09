output "id" {
  description = "Numeric instance ID."
  value       = hypercloud_vm.this.id
}

output "state" {
  value = hypercloud_vm.this.state_name
}

output "ip_addresses" {
  value = hypercloud_vm.this.ip_addresses
}
