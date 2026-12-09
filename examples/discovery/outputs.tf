output "platform" {
  description = "HyperCloud version information."
  value = {
    version = data.hypercloud_system_version.this.version
    product = "${data.hypercloud_system_version.this.product_name} ${data.hypercloud_system_version.this.product_release}"
  }
}

output "templates" {
  description = "VM templates you can instantiate from (use the id in hypercloud_vm.template_id)."
  value = [for t in data.hypercloud_templates.all.templates : {
    id    = t.id
    name  = t.name
    owner = t.user_name
  }]
}

output "images" {
  description = "Disk images, their type and state."
  value = [for i in data.hypercloud_images.all.images : {
    id      = i.id
    name    = i.name
    type    = i.type
    state   = i.state
    size_mb = i.size_mb
  }]
}

output "networks" {
  description = "Virtual networks VMs can attach to."
  value = [for n in data.hypercloud_networks.all.networks : {
    id          = n.id
    name        = n.name
    bridge      = n.bridge
    used_leases = n.used_leases
  }]
}

output "security_groups" {
  description = "Security groups available for VM NICs."
  value = [for sg in data.hypercloud_security_groups.all.security_groups : {
    id   = sg.id
    name = sg.name
  }]
}

output "datastores" {
  description = "Datastores with capacity (image datastores are where hypercloud_image lives)."
  value = [for ds in data.hypercloud_datastores.all.datastores : {
    id      = ds.id
    name    = ds.name
    type    = ds.type
    free_mb = ds.free_mb
  }]
}

output "hosts" {
  description = "Compute hosts and their state."
  value = [for h in data.hypercloud_hosts.all.hosts : {
    id      = h.id
    name    = h.name
    state   = h.state
    cluster = h.cluster
  }]
}

output "cluster_membership" {
  description = "IDs of the hosts/datastores/networks in the inspected cluster."
  value = {
    name          = data.hypercloud_cluster.main.name
    host_ids      = data.hypercloud_cluster.main.host_ids
    datastore_ids = data.hypercloud_cluster.main.datastore_ids
    network_ids   = data.hypercloud_cluster.main.network_ids
  }
}
