output "selected" {
  description = "What discovery chose — verify this before trusting the deployment."
  value = {
    template       = { id = local.template.id, name = local.template.name }
    network        = { id = local.network.id, name = local.network.name }
    security_group = { id = local.sec_group.id, name = local.sec_group.name }
  }
}

output "vm" {
  value = {
    id    = hypercloud_vm.this.id
    state = hypercloud_vm.this.state_name
    ips   = hypercloud_vm.this.ip_addresses
  }
}
