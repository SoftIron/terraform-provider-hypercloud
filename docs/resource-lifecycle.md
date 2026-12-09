# Resource Lifecycle

How each managed resource behaves through create, update, replace, delete,
drift, and failure. The per-resource reference pages
([vm](resources/vm.md), [network](resources/network.md),
[security_group](resources/security_group.md), [image](resources/image.md))
repeat the essentials; this page explains the model.

## Identity

Every resource's identity is its **numeric HyperCloud ID**, captured at
creation and stored as `id` in state. Names are never used to locate, update,
or delete anything, so renaming an object (in Terraform or the dashboard)
never risks touching the wrong one.

## Create

| Resource | What happens | Completion signal | Default timeout |
| --- | --- | --- | --- |
| `hypercloud_vm` | Template instantiate → poll | VM reaches a stable state (ACTIVE with LCM state RUNNING, or HOLD if `hold`); fails on LCM `*_FAILURE` states | 15m (`timeouts.create`) |
| `hypercloud_network` | Create → read back | API create returns | — |
| `hypercloud_security_group` | Create → read back | API create returns | — |
| `hypercloud_image` | Create → poll | Image state READY (fails on ERROR) | 20m (`timeouts.create`) |

If a VM or image fails to become ready, the resource ID is still written to
state so you can inspect it or `terraform destroy` it — you are never left
with an untracked object from a failed apply. A subsequent apply replaces the
failed (tainted) resource.

## Update in place vs replacement

In-place updates are limited to what the API can change safely on a live
object:

| Resource | In place | Forces replacement |
| --- | --- | --- |
| `hypercloud_vm` | `name`, `group_id`, `permissions`, `desired_power_state`, `terminate_hard` | `template_id`, `vcpu`, `cpu`, `memory_mb`, `disk_size_mb`, `hold`, `disk_copy`, `context`, `network`, `disk`, `security_groups`, `data` |
| `hypercloud_network` | `name`, `template` | `cluster_id` |
| `hypercloud_security_group` | `name`, `template` (then committed to members) | — |
| `hypercloud_image` | `name`, `type`, `template` | `datastore_id`, `enforce_capacity` |

The VM list is deliberately strict: the instantiate API cannot reshape a
running VM, so pretending sizing is updatable would either silently do nothing
or require destructive tricks. Terraform's plan always tells you when a change
means replacement — read it.

`template` updates on network/security-group/image use **replace semantics**:
the API-side template becomes exactly `NAME` plus your configured body.

## Delete

Deletes are verified, not fire-and-forget:

- **VM**: `terminate` (or `terminate-hard` when `terminate_hard = true`),
  then poll until the instance is gone or DONE (default 15m).
- **Network / security group / image**: DELETE, then poll until the object
  404s (default 5m). If the object survives — a network with active leases, a
  security group still attached to a VM, an image still used by a VM — the
  destroy **fails with an error** instead of dropping a live object from
  state. Destroy the dependents first; reference-based configurations get
  this ordering automatically.

Objects already deleted out-of-band produce a clean no-op delete.

## Drift and external changes

On every refresh the provider re-reads the object:

- Deleted externally (or VM in DONE) → removed from state; next plan
  recreates it.
- Renamed externally → name drift shown in the plan.
- VM power state changed externally → detected when `desired_power_state` is
  set; the plan proposes reconciling it.
- **Not detected:** out-of-band edits to free-form `template` bodies and to
  VM sizing (the API does not echo these back in diffable form). Inspect the
  computed `template_json` if you suspect drift. This is the provider's most
  significant drift limitation — see [known limitations](known-limitations.md).

## Interruptions and partial failures

- Terraform interrupt (Ctrl-C) cancels the in-flight API call and polling via
  context cancellation; no retry loops continue in the background.
- If the provider loses connectivity after a create request was accepted, the
  ID may not have been captured — check `hypercloud_vms`/`hypercloud_images`
  for the orphan and either `terraform import` it or delete it manually.
  During polling, transient API errors (429/5xx, connection blips) are
  tolerated for several consecutive polls before failing.
- A failed multi-resource apply leaves successfully created resources in
  state as normal Terraform behavior; re-running apply continues.

## Repeated applies

A clean apply followed by `terraform plan` shows **no changes** — computed
attributes use `UseStateForUnknown` where stable, data-source results are
sorted by ID, and generated template payloads are deterministic (sorted
context keys). If you ever see a perpetual diff, that is a bug; please report
it with the plan output.
