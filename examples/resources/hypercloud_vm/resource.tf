# Find a template to instantiate from. one() fails the plan if the name does
# not match exactly one template — safer than silently picking the first.
data "hypercloud_templates" "base" {
  name = "ubuntu-22.04"
}

# Find an existing virtual network to attach.
data "hypercloud_networks" "private" {
  name = "private"
}

# A managed security group for the VM's NIC.
resource "hypercloud_security_group" "web" {
  name = "web-sg"

  template = <<-EOT
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "22" ]
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "80,443" ]
  EOT
}

resource "hypercloud_vm" "web" {
  name        = "web-01"
  template_id = one(data.hypercloud_templates.base.templates).id

  # Override template sizing. Changing any of these forces VM replacement.
  vcpu      = 2
  memory_mb = 2048

  # Reconciled in place after create and on change: "running" | "poweroff" | "suspended".
  desired_power_state = "running"

  # cloud-init / contextualization values. Stored in Terraform state:
  # use public keys only, never passwords or private keys.
  context = {
    SSH_PUBLIC_KEY = file("~/.ssh/id_ed25519.pub")
    SET_HOSTNAME   = "web-01"
  }

  # Attach a NIC on the private network, protected by the managed group.
  network {
    network_id      = one(data.hypercloud_networks.private.networks).id
    security_groups = [hypercloud_security_group.web.id]
  }

  timeouts {
    create = "20m"
    delete = "10m"
  }
}

output "web_ip_addresses" {
  value = hypercloud_vm.web.ip_addresses
}

output "web_state" {
  value = hypercloud_vm.web.state_name
}
