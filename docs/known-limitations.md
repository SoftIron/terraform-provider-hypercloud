# Known Limitations

Honest, specific, current. If a limitation blocks you, open an issue — knowing
demand exists changes priorities.

## VM shape changes force replacement

`vcpu`, `cpu`, `memory_mb`, `disk_size_mb`, `hold`, `disk_copy`, `context`,
`network` blocks, `disk` blocks, `security_groups`, and `data` all force
**destroy and recreate**. The Manifold instantiate API builds a VM from a
template plus overrides; it has no safe way to reshape a running VM. Only
`name`, `group_id`, `permissions` and `desired_power_state` update in place.
Plan output always shows the replacement — treat resizing a live VM as the
disruptive operation it really is.

## Free-form template bodies are write-only

`hypercloud_network.template`, `hypercloud_security_group.template`,
`hypercloud_image.template`, and `hypercloud_vm.data` are sent to the API but
not read back in a diffable form. Consequences:

- Out-of-band edits (dashboard, HyperShell) to rules/address ranges/image
  properties are **not detected as drift**.
- After `terraform import`, these fields are empty in state; reconcile from
  the computed `template_json` (see the [import guide](importing-existing-resources.md)).
- Updates use replace semantics: the API-side template becomes exactly `NAME`
  plus your configured body, which can drop keys added out-of-band.

Treat Terraform as the single source of truth for these objects.

## Secrets in state

Anything you put in `context`, `data`, or `template` bodies is stored in
plain text in Terraform state. The provider cannot know which of your keys
are secret. Use SSH public keys, not passwords; protect and encrypt your
state backend.

## disk_size_mb is best-effort

It emits a `DISK = [ SIZE = ... ]` override targeting the template's first
disk. Multi-disk templates and driver-specific merge behavior are not
validated; confirm the resulting disk size on first use in your environment.
For multi-disk VMs prefer `disk` blocks, which describe the list explicitly;
the two are mutually exclusive.

## Disk and NIC overrides are matched positionally

The API pairs each emitted `DISK`/`NIC` override with the template entry at the
same index. Reordering `disk` or `network` blocks therefore changes which
template entry each one overrides — and since both force replacement, a
reorder destroys and recreates the VM. Keep the order stable.

## ip_addresses cannot identify an interface

`ip_addresses` is a flat list built by walking NIC entries in template order and
appending each address (`IP`, `IP6`, `IP6_GLOBAL`, `IP6_ULA`). On a multi-NIC VM
the list cannot say which NIC an address came from, and a single IPv6 address
appearing on an earlier NIC shifts every later index. **Use the `nics` attribute
instead** and select an interface by its `network_id`:

```hcl
replication_ip = one([
  for n in hypercloud_vm.storage.nics : n.ip
  if n.network_id == hypercloud_network.replication.id
])
```

Both are best-effort: they parse the instance's NIC template entries, so NICs
attached outside the template, or drivers that report addresses elsewhere, may
not appear.

## Group ownership is modeled; user ownership is not

`hypercloud_vm.group_id` sets the owning group through the ownership endpoint.
It takes a numeric GID, which the `hypercloud_group` data source resolves from
a name:

```hcl
data "hypercloud_group" "owner" {
  name = "SoftIron Systems"
}

resource "hypercloud_vm" "app" {
  group_id = data.hypercloud_group.owner.id
  # ...
}
```

Reassigning the owning *user* is not modeled — that crosses tenancy boundaries
and is deliberately out of scope. Group and user administration (creating,
deleting, or changing membership) is likewise not modeled; `hypercloud_group`
is read-only.

Leaving `group_id` unset means the VM lands in whatever group the authenticating
account's default assigns; the provider neither reads nor asserts it.

## Not modeled (intentionally)

- Disk and NIC hot-attach/detach on existing VMs.
- VM snapshots, backups, and restore.
- Individual power verbs beyond declarative `desired_power_state`
  (`running`, `poweroff`, `suspended`) — no reboot/stop/undeploy actions.
- Lock/unlock, VM password changes, hooks.
- User, group, and tenant administration — creating, deleting, or changing the
  membership of a group. A VM's own group and access bits are modeled
  (`group_id`, `permissions`), and groups are readable through the
  `hypercloud_group` data source.
- Template and cluster/host management (read-only by design).
- Bare-metal provisioning.

These are imperative or administrative operations without a safe declarative
representation in the current API; modeling them as resources would create
false state.

## Image `type` cannot be cleared

Setting `type` calls the change-type endpoint; removing the attribute leaves
the API value unchanged. Set it explicitly if you need a specific type.

## No request retry for one-shot calls

Create/update/delete calls are not retried on 429/5xx (only polling loops
tolerate transient errors), because the API offers no idempotency tokens and
a retried create could produce duplicates. A failed apply is safe to re-run.

## Eventual consistency

A freshly created VM may briefly 404 before becoming visible; the provider's
pollers absorb this. Data sources read live API state — objects created
milliseconds earlier by concurrent automation may be missing from a
data-source result until the next refresh.

## API surface is v3-preview

The provider standardizes on the Manifold `v3-preview/cloud` path family.
SoftIron may evolve these endpoints; provider releases track them.

## Provider-side validation is deliberately narrow

The provider validates only what is invariantly true of HyperCloud: syntax
(duration strings, regular expressions, octal permission digits, numeric IDs)
and rules that cannot change (a name cannot be empty, a CPU share cannot be zero
or negative, an ID cannot be negative).

It does **not** duplicate cluster policy — VM sizing limits, quota, datastore
capacity, allowed image types, network address-range rules. Those are set by
your HyperCloud administrator and can change, so a copy inside the provider
would go stale and start rejecting configurations the cluster would accept.
HyperCloud stays authoritative for its own policy; where it rejects something,
the provider passes its explanation through in full rather than paraphrasing it.

The practical consequence is that some mistakes are only caught at apply time,
not plan time. That is a deliberate trade, not an oversight.

## Provider configuration is not verified until first use

Provider configuration is validated for *shape* at configure time — a missing
endpoint, an unparseable timeout, or a malformed URL fails immediately, before
any resource is touched. Whether the endpoint is reachable, the certificate is
trusted, and the credentials are accepted is not checked until the first API
call.

This means a bad password or an untrusted certificate surfaces during a data
source read or a resource operation, and the diagnostic names that operation
rather than the provider block. The explanation is correct and complete; it is
simply attached to the first thing that tripped over the problem.

This is a deliberate trade: probing the API during configure would make
`terraform plan` require network access to the cluster, which breaks offline and
air-gapped workflows.

## Validation coverage

VM lifecycle behavior is validated against real clusters. Network, security
group, and image lifecycles have full mock-API coverage; their destructive
lab validation is performed privately by SoftIron and is still being
expanded — see [testing/public-validation.md](testing/public-validation.md).
