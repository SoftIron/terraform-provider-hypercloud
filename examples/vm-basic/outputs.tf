output "vm_id" {
  description = "Numeric instance ID (also the import ID)."
  value       = hypercloud_vm.this.id
}

output "vm_state" {
  description = "Human-readable VM state."
  value       = hypercloud_vm.this.state_name
}

output "vm_ip_addresses" {
  description = "IP addresses reported by the VM's NICs (best-effort)."
  value       = hypercloud_vm.this.ip_addresses
}
