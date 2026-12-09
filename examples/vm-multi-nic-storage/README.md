# Multi-NIC, multi-disk storage nodes

A fleet of storage nodes, each with a **public** and a **replication** NIC and
a boot disk plus several data disks. This is the shape a Ceph-style storage
tier needs, and it exercises the parts of the provider that a single-NIC,
single-disk VM never touches.

What it demonstrates:

- **`nics`** — picking an address off a *specific* interface by `network_id`
  instead of indexing `ip_addresses` positionally.
- **`disk` blocks** — describing a whole multi-disk layout, generated with
  `dynamic`, rather than nudging one disk with `disk_size_mb`.
- **NIC attributes** — `model`, `virtio_queues` on a `network` block, without
  having to abandon the block and hand-write raw `NIC = [ ... ]` lines in
  `data`.
- **`template_json`** — reading `GATEWAY` / `NETWORK_MASK` off an existing
  network, which the typed data-source fields do not expose.
- **`group_id` / `permissions`** — placing VMs in a specific group with
  specific access bits, with `hypercloud_group` turning the group *name* into
  the numeric GID the API wants.

## The positional-index hazard

`ip_addresses` is one flat list of every NIC's addresses in template order. On
a two-NIC node, `ip_addresses[1]` *looks* like the replication address — and is,
right up until an IPv6 address appears on the public NIC. Then every index
shifts, each node quietly receives the wrong replication address, and nothing
in Terraform reports an error. Select by `network_id` instead; see
[outputs.tf](outputs.tf).

## Ordering matters

`disk` and `network` blocks are emitted in declared order and the API matches
them to the template positionally. Reordering them changes which template entry
each one overrides, and since both force replacement, a reorder destroys and
recreates every node. Keep the boot disk first and generate the data disks from
a stable `range()`.

## What gets created / destroyed

- Created: one security group and `node_count` VMs.
- Destroyed by `terraform destroy`: the VMs first, then the security group. The
  two networks are read-only inputs and are never touched.

## Prerequisites

- Provider credentials in `HYPERCLOUD_*` environment variables.
- Two existing networks, and a template whose disk list has at least as many
  entries as you declare `disk` blocks.
- An image to back the data disks (`data_disk_image_id`).
- If you set `group_name`, a group with that exact name that the authenticating
  account can see. The `hypercloud_group` data source resolves it to a GID and
  fails the plan if the name matches zero or more than one group. Leave it
  unset to accept the API account's default group.

## Variables

See [variables.tf](variables.tf). `group_id` and `permissions` default to
`null`, which leaves both to the cluster's defaults.

## Usage

```bash
terraform init
terraform plan -var-file=terraform.tfvars
terraform apply -var-file=terraform.tfvars
```

Check the plan before applying: changing any sizing input, NIC or disk block
replaces the VMs.
