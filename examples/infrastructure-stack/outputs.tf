output "network" {
  description = "The stack network."
  value = {
    id     = hypercloud_network.stack.id
    bridge = hypercloud_network.stack.bridge
  }
}

output "security_groups" {
  description = "Per-tier security group IDs."
  value = {
    web = hypercloud_security_group.web.id
    app = hypercloud_security_group.app.id
  }
}

output "web_vm" {
  value = {
    id    = hypercloud_vm.web.id
    state = hypercloud_vm.web.state_name
    ips   = hypercloud_vm.web.ip_addresses
  }
}

output "app_vm" {
  value = {
    id    = hypercloud_vm.app.id
    state = hypercloud_vm.app.state_name
    ips   = hypercloud_vm.app.ip_addresses
  }
}
