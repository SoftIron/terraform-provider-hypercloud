# List all templates whose name matches a regex.
data "hypercloud_templates" "ubuntu" {
  name_regex = "^ubuntu-"
}

output "ubuntu_template_ids" {
  value = [for t in data.hypercloud_templates.ubuntu.templates : t.id]
}

# Look up a single template by exact name for use with hypercloud_vm.
data "hypercloud_templates" "base" {
  name = "ubuntu-22.04"
}

locals {
  base_template_id = one(data.hypercloud_templates.base.templates).id
}
