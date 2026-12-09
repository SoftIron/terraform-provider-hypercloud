resource "hypercloud_network" "private" {
  name       = "private-net"
  cluster_id = 0

  # Free-form network template body (NAME is added automatically).
  template = <<-EOT
    VN_MAD = "bridge"
    BRIDGE = "br0"
    AR = [ TYPE = "IP4", IP = "10.0.10.10", SIZE = "100" ]
  EOT
}

output "private_network_id" {
  value = hypercloud_network.private.id
}
