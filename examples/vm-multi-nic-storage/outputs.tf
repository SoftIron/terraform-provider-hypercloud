# Select each address by the network it is on. Indexing ip_addresses
# positionally would break the moment an IPv6 address appears on any earlier
# NIC, silently shifting every later index.
output "public_ips" {
  description = "Public address of each node, keyed by node."
  value = {
    for k, vm in hypercloud_vm.node : k => one([
      for n in vm.nics : n.ip if n.network_id == local.public_network.id
    ])
  }
}

output "replication_ips" {
  description = "Replication address of each node, keyed by node."
  value = {
    for k, vm in hypercloud_vm.node : k => one([
      for n in vm.nics : n.ip if n.network_id == local.replication_network.id
    ])
  }
}

output "public_network_addressing" {
  description = "Addressing attributes read out of the public network's template body."
  value = {
    gateway      = local.gateway
    network_mask = local.network_mask
  }
}

output "node_groups" {
  description = "Owning group of each node, as reported by the API."
  value       = { for k, vm in hypercloud_vm.node : k => vm.group_name }
}
