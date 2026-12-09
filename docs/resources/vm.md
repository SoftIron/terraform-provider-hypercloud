---
page_title: "hypercloud_vm Resource - hypercloud"
subcategory: ""
description: |-
  Manages a HyperCloud VM (instance) created from a template via the Manifold instantiate API. Template-shaping inputs (vcpu, cpu, memory, disks, context, network, security groups, raw data) are composed into a HyperCloud template override. Changing any of them forces replacement; name, group_id, permissions and desired_power_state update in place.
---

# hypercloud_vm (Resource)

Manages a HyperCloud VM (instance) created from a template via the Manifold instantiate API. Template-shaping inputs (vcpu, cpu, memory, disks, context, network, security groups, raw data) are composed into a HyperCloud template override. Changing any of them forces replacement; name, group_id, permissions and desired_power_state update in place.

## What this resource represents

A HyperCloud **instance** (virtual machine) created from a registered VM
template. Terraform owns the instance for its whole life: it instantiates the
template, waits for the VM to reach a stable state, and terminates it on
destroy. Terraform does **not** own the template — that is read via the
`hypercloud_templates` data source.

Identity is the numeric instance ID assigned by HyperCloud at creation. Names
are labels only: they are not unique, never used to locate or delete the VM,
and can be changed in place.

## Lifecycle behavior

- **Create** instantiates the template, then polls until the VM reaches a
  stable state (ACTIVE with LCM state RUNNING, or HOLD when `hold = true`),
  honoring the `create` timeout (default 15m). If the VM fails to become
  ready, its ID is still recorded in state so you can inspect or destroy it.
- **Update in place** is supported for `name`, `group_id`, `permissions` and
  `desired_power_state` only.
- **Replacement** is forced by every template-shaping input: `template_id`,
  `vcpu`, `cpu`, `memory_mb`, `disk_size_mb`, `hold`, `disk_copy`, `context`,
  `network`, `disk`, `security_groups`, and `data`. The instantiate API cannot
  reshape a running VM safely, so the provider is explicit about it: changing
  sizing destroys and recreates the VM. Plan output always shows this.
- **Delete** issues `terminate` (or `terminate-hard` when
  `terminate_hard = true`) and waits until the instance is gone or DONE,
  honoring the `delete` timeout (default 15m).
- **Drift**: `name`, power state (when `desired_power_state` is set), and the
  computed attributes are refreshed on every read. If the VM is deleted
  outside Terraform (or reaches DONE), it is removed from state and the next
  plan recreates it.
- **Power state**: when `desired_power_state` is set (`running`, `poweroff`,
  `suspended`), the provider reconciles it idempotently after create and on
  update, and detects external power changes. Leave it unset to ignore power
  state entirely.

## Dependencies

Reference other objects by ID so Terraform orders operations correctly:

- `template_id` from `hypercloud_templates` (must exist first).
- `network.network_id` from `hypercloud_network` resources or the
  `hypercloud_networks` data source.
- `security_groups` / `network.security_groups` from
  `hypercloud_security_group` resources or the data source.

When these references are expressed in configuration, `terraform destroy`
automatically removes the VM before the networks and security groups it uses.

## Reading an address off a specific interface

`ip_addresses` flattens every NIC's addresses into one ordered list, so on a
multi-NIC VM it cannot tell you which interface an address belongs to — and one
IPv6 address on an earlier NIC shifts every later index. Use `nics` and select
by `network_id` instead of by position:

```hcl
locals {
  replication_ip = one([
    for n in hypercloud_vm.storage.nics : n.ip
    if n.network_id == hypercloud_network.replication.id
  ])
}
```

## Disks and NICs are matched positionally

`disk` and `network` blocks are emitted in declared order, and the API pairs
each override with the template entry at the same index. Reordering the blocks
changes which template entry each one overrides; because both force
replacement, a reorder destroys and recreates the VM. Generate them with a
stable ordering:

```hcl
resource "hypercloud_vm" "osd_node" {
  # ... boot disk first, then one OSD disk per index
  dynamic "disk" {
    for_each = range(var.osd_disk_count)
    content {
      image_id   = var.osd_image_id
      dev_prefix = "sd"
    }
  }
}
```

`disk` blocks describe the whole disk list explicitly and are mutually
exclusive with `disk_size_mb`, which only nudges the size of the template's
first disk.

## Group and permissions

`group_id` and `permissions` are applied through the instance's ownership and
permissions endpoints *after* the VM is created, and both update in place.
`permissions` uses the familiar three-digit octal form, where each digit is the
sum of USE=4, MANAGE=2 and ADMIN=1 — so `"660"` grants use and manage to the
owner and the group, and nothing to others.

`group_id` is a numeric GID. Resolve one from a group name with the
`hypercloud_group` data source, which errors if the name matches zero or more
than one group:

```hcl
data "hypercloud_group" "owner" {
  name = "SoftIron Systems"
}

resource "hypercloud_vm" "app" {
  group_id    = data.hypercloud_group.owner.id
  permissions = "660"
  # ...
}
```

Leave both unset to accept whatever the authenticating account's defaults
produce. Reassigning the owning *user* is not modeled — that moves an object
across tenancy boundaries and is out of scope.

## Example Usage

```terraform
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
```

<!-- schema generated by tfplugindocs -->
## Schema

### Required

- `name` (String) VM name. Updatable in place.
- `template_id` (Number) ID of the template to instantiate from.

### Optional

- `context` (Map of String) Key/value pairs merged into the VM CONTEXT section.
- `cpu` (Number) Physical CPU share (overrides the template CPU).
- `data` (String) Raw HyperCloud template override appended verbatim after generated blocks. For advanced use.
- `desired_power_state` (String) Desired power state, reconciled idempotently after create and on update. One of "running", "poweroff", or "suspended". Leave unset to let the provider ignore power state (the VM keeps whatever state the template/hold produced).
- `disk` (Block List) Disks to attach, replacing the template's disk list. Blocks are emitted in declared order and the API matches them to the template positionally, so ordering is significant. Mutually exclusive with `disk_size_mb`. (see [below for nested schema](#nestedblock--disk))
- `disk_copy` (Boolean) Copy the template's disk images instead of referencing them.
- `disk_size_mb` (Number) Override the size (MB) of the template's first disk. Best-effort; see provider docs. Mutually exclusive with `disk` blocks, which describe the whole disk list explicitly.
- `group_id` (Number) ID of the group that owns the VM. Applied after creation via the ownership endpoint and updatable in place. Leave unset to keep the group the API account's default assigns. Takes a numeric group ID; use the `hypercloud_group` data source to resolve one from a group name.
- `hold` (Boolean) Start the VM in the HOLD state instead of scheduling it for deployment.
- `memory_mb` (Number) Memory in MB (overrides the template MEMORY).
- `network` (Block List) Network interfaces to attach. Each becomes a NIC override. (see [below for nested schema](#nestedblock--network))
- `permissions` (String) Access bits as three octal digits (owner, group, other), each the sum of USE=4, MANAGE=2, ADMIN=1 — for example "660". Applied after creation and updatable in place. Leave unset to keep the cluster default.
- `security_groups` (List of Number) Security group IDs applied to NICs that do not declare their own.
- `terminate_hard` (Boolean) When destroying, use the "terminate-hard" action instead of a graceful "terminate".
- `timeouts` (Block, Optional) (see [below for nested schema](#nestedblock--timeouts))
- `vcpu` (Number) Number of virtual CPUs (overrides the template VCPU).

### Read-Only

- `created_at` (String) VM start time as reported by the API.
- `group_name` (String) Name of the owning group, as reported by the API.
- `id` (String) Instance ID.
- `ip_addresses` (List of String) Best-effort flat list of every NIC address, in template order. Cannot distinguish which NIC an address belongs to; use `nics` for that.
- `nics` (Attributes List) Observed network interfaces in template order, each keeping its addresses associated with the interface. Prefer this over `ip_addresses` on multi-NIC VMs: select an interface by its `network_id` rather than by position. (see [below for nested schema](#nestedatt--nics))
- `state` (Number) Numeric VM STATE.
- `state_name` (String) Human-readable VM state.

<a id="nestedblock--disk"></a>
### Nested Schema for `disk`

Optional:

- `dev_prefix` (String) Device name prefix, e.g. "sd" or "vd". Emitted as DEV_PREFIX.
- `image_id` (Number) ID of the image backing this disk. Omit for a volatile disk sized by `size_mb`.
- `size_mb` (Number) Disk size in MB.
- `target` (String) Guest device name, e.g. "vdb". Emitted as TARGET.


<a id="nestedblock--network"></a>
### Nested Schema for `network`

Required:

- `network_id` (Number) Virtual network ID to attach.

Optional:

- `ip` (String) Request a specific address from the network's pool. Emitted as IP.
- `model` (String) NIC device model, e.g. "virtio". Emitted as MODEL.
- `security_groups` (List of Number) Security group IDs for this NIC.
- `virtio_queues` (String) Number of virtio queues, or "auto". Emitted as VIRTIO_QUEUES; only meaningful when `model` is a virtio variant.


<a id="nestedblock--timeouts"></a>
### Nested Schema for `timeouts`

Optional:

- `create` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours).
- `delete` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours). Setting a timeout for a Delete operation is only applicable if changes are saved into state before the destroy operation occurs.
- `update` (String) A string that can be [parsed as a duration](https://pkg.go.dev/time#ParseDuration) consisting of numbers and unit suffixes, such as "30s" or "2h45m". Valid time units are "s" (seconds), "m" (minutes), "h" (hours).


<a id="nestedatt--nics"></a>
### Nested Schema for `nics`

Read-Only:

- `ip` (String) IPv4 address, if any.
- `ip6` (String) IPv6 address, if any.
- `ip6_global` (String) Global IPv6 address, if any.
- `ip6_ula` (String) Unique-local IPv6 address, if any.
- `mac` (String) MAC address, if reported.
- `network` (String) Name of the attached virtual network.
- `network_id` (Number) ID of the attached virtual network.
- `nic_id` (Number) NIC index within the VM.

## Import

Import uses the numeric instance ID:

```shell
# Import an existing VM by its numeric instance ID.
# The provider recovers template_id and the boolean defaults from the VM, so a
# minimal matching configuration plans clean. Sizing inputs (vcpu, memory_mb,
# context, ...) are write-only overrides the API does not echo back: leave
# them unset for imported VMs, and always run `terraform plan` before apply.
terraform import hypercloud_vm.web 4242
```

The provider recovers `template_id` from the VM's template metadata and
backfills `hold`/`disk_copy`/`terminate_hard` defaults, so a configuration that
matches the real VM plans clean after import. Sizing inputs (`vcpu`,
`memory_mb`, `context`, …) are write-only template overrides the API does not
echo back: leave them out of the configuration (or set them to the values the
VM actually has) and **run `terraform plan` before any apply** — if the plan
proposes replacement, the configuration does not match the imported VM. See
the [import guide](../importing-existing-resources.md).

## Security considerations

`context` and `data` are stored in Terraform state in plain text. Do not put
passwords or private keys in them; inject SSH **public** keys and fetch
secrets at boot from a secret manager instead. Protect your state backend.
