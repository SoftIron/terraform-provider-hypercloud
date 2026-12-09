# Resolve a group name to the numeric GID that hypercloud_vm.group_id needs.
# A name that matches zero or more than one group is an error, not an empty
# result — so a typo fails the plan instead of silently leaving VMs ungrouped.
data "hypercloud_group" "owner" {
  name = "SoftIron Systems"
}

resource "hypercloud_vm" "app" {
  name        = "app-01"
  template_id = 42

  group_id    = data.hypercloud_group.owner.id
  permissions = "660" # owner+group use/manage, nothing for others
}

# Or look up by ID, to read a group's name and membership.
data "hypercloud_group" "by_id" {
  id = 100
}

output "owner_group_members" {
  value = data.hypercloud_group.by_id.user_ids
}
