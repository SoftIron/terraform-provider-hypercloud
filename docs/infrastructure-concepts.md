# Infrastructure Concepts

What you need to know about HyperCloud before managing it with Terraform.
HyperCloud is SoftIron's private cloud platform; its API (Manifold) exposes an
OpenNebula-style object model.

## The objects

**Templates** are reusable VM blueprints prepared by your platform
administrator: base OS disk, default sizing, network defaults,
contextualization. Every VM this provider creates is *instantiated from a
template*. Terraform **reads** templates (via `hypercloud_templates`) but does
not create or modify them.

**Images** are disk images stored in a datastore: OS images (bootable roots),
CD-ROMs (ISOs), and datablocks (blank or persistent data disks). Templates
reference images. Terraform can **manage** images (`hypercloud_image`) —
registering them from a URL or creating empty datablocks — and read them
(`hypercloud_images`).

**VMs (instances)** are running machines created from templates. Terraform
**manages** them (`hypercloud_vm`): sizing overrides, contextualization,
NICs, security groups, desired power state, and termination.

**Networks** are virtual networks VMs attach NICs to. Each has a driver
(`VN_MAD`), usually a bridge, and one or more address ranges (`AR`) that hand
out IPs. Terraform can **manage** networks (`hypercloud_network`) or attach to
existing ones found via `hypercloud_networks`.

**Security groups** are named firewall rule sets applied to VM NICs. Rules are
`RULE = [...]` blocks (protocol, direction, port ranges). Terraform
**manages** them (`hypercloud_security_group`). When rules change, the
provider commits the group so member VMs pick up the change — and fails the
apply if that propagation fails.

**Datastores** hold images and running VM disks, with capacity you can query
(`hypercloud_datastores`). Terraform **reads** datastores; you choose one when
creating an image.

**Clusters and hosts** group compute and storage. `hypercloud_cluster` reads
one cluster's membership (host/datastore/network IDs); `hypercloud_hosts`
lists hosts. Terraform **reads** these for placement decisions; it does not
manage cluster topology. VM placement onto specific hosts is decided by the
HyperCloud scheduler, not by this provider.

## IDs vs names

Every object has a **numeric ID** (stable, unique, assigned at creation) and a
**name** (a mutable label that is *not* unique). The provider:

- uses IDs for all identity, lookups by managed resources, and deletion —
  never names;
- imports resources by ID;
- lets data sources filter by name, but returns lists precisely because names
  can collide. Use `one(...)` to require exactly one match.

If two templates are both named `ubuntu-22.04`, `one()` fails your plan
instead of deploying from an arbitrary one. That is deliberate.

### Name matching is exact

HyperCloud compares names byte for byte. Capitalisation matters, and leading or
trailing whitespace is significant and not trimmed — `"SoftIron Systems"` and
`"softiron systems "` are three-way distinct from each other and from
`"SoftIron  Systems"` with a double space.

The provider does not normalise names on your behalf. Normalising would mean
Terraform silently operating on infrastructure you did not name, which is a
worse failure than a rejected plan. Instead, when a lookup fails, it identifies
which kind of difference it found — capitalisation, surrounding whitespace,
internal spacing, or a likely misspelling — so the cause is stated rather than
left for you to spot. See [troubleshooting](troubleshooting.md#names-ids-and-lookups).

## Free-form template bodies

HyperCloud describes most object internals in its own key/value template
syntax (`KEY = "value"`, `BLOCK = [ K = "v", ... ]`). The provider exposes
that directly in three places:

- `hypercloud_network.template` — driver/bridge/address ranges,
- `hypercloud_security_group.template` — firewall rules,
- `hypercloud_image.template` — source path/size/format,
- `hypercloud_vm.data` — advanced raw overrides appended to the generated
  instantiate payload.

The provider adds the `NAME` line for you. These bodies are **write-only**:
the API does not echo them back in a diffable form, so out-of-band edits are
not detected (the observed value is available as the computed
`template_json`). Treat the Terraform configuration as the source of truth
and avoid editing these objects in the dashboard.

## What Terraform owns vs reads

| Owns (full lifecycle) | Reads only |
| --- | --- |
| VMs created by `hypercloud_vm` | Templates |
| Networks created by `hypercloud_network` | Datastores |
| Security groups created by `hypercloud_security_group` | Clusters, hosts |
| Images created by `hypercloud_image` | System version, existing VMs/objects via data sources |

Terraform never adopts objects it did not create unless you explicitly
`terraform import` them.

## Dependencies and ordering

Express relationships as references and Terraform orders everything:

```
image (optional) ──▶ template (read) ──▶ VM
network ─────────────────────────────▶ VM (NIC)
security group ──────────────────────▶ VM (NIC)
```

On destroy, Terraform reverses the order: VMs go first, then the networks and
security groups they used. The provider additionally verifies deletions
completed (a network with active leases or a group still attached to a VM
fails the destroy rather than silently orphaning the object).

## Intentionally excluded operations

Imperative, one-shot, or secret-bearing operations are not modeled as
Terraform resources: individual power actions beyond the declarative
`desired_power_state`, snapshot/backup/restore, lock/unlock, live disk/NIC
attach/detach, VM password changes, user/group/tenant administration, and
bare-metal provisioning. See [known limitations](known-limitations.md) for the
full list and the reasoning.
