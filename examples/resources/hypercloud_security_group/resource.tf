resource "hypercloud_security_group" "web" {
  name = "web-sg"

  # Free-form rules (NAME is added automatically). Each RULE is a block.
  template = <<-EOT
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "22" ]
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "80,443" ]
    RULE = [ PROTOCOL = "ICMP", RULE_TYPE = "inbound" ]
  EOT
}

output "web_sg_id" {
  value = hypercloud_security_group.web.id
}
