output "fleet" {
  description = "Every fleet member's ID, state, and IPs, keyed by member name."
  value = {
    for key, vm in hypercloud_vm.fleet : key => {
      id    = vm.id
      state = vm.state_name
      ips   = vm.ip_addresses
    }
  }
}
