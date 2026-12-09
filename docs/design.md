# Design Note — `terraform-provider-hypercloud`

This document records the design decisions behind the provider. It is the
authoritative reference for *why* the provider is shaped the way it is. The
companion document [`hypershell-mapping.md`](./hypershell-mapping.md) is the
behavioural coverage inventory.

## Provider scope

The provider exposes a **safe, declarative** subset of the SoftIron HyperCloud
Manifold API. The resource model (instances, templates, images, virtual
networks, security groups, datastores, hosts, clusters, zones) and the integer
"STATE/LCM_STATE" lifecycle semantics follow the HyperCloud conventions exposed
by the Manifold API.

The MVP deliberately favours **read-only data sources** plus a single,
carefully-modelled managed resource (`hypercloud_vm`). Imperative, one-shot, or
non-idempotent operations from HyperShell/the Python client (power actions,
snapshot restore, backup restore, lock/unlock, password changes, repair hooks)
are **excluded** from the MVP because they have no safe declarative
representation. See "Intentionally excluded" below.

## API facts established during discovery

These were verified against the bundled `swagger.json` (Swagger 2.0,
`basePath: /manifold-api`, 378 paths) and the reference Go/Python/PowerShell
clients in `manifold-api-scripts/`.

| Concern | Finding |
| --- | --- |
| Auth login | `GET /manifold-api/login` with HTTP **Basic** auth header. Returns `{"token": "...", "refresh_token": "..."}`. |
| Authenticated calls | `Authorization: Bearer <token>`. (Swagger declares both `BasicAuth` and a `Token` apiKey scheme.) |
| Token format | JWT. Expiry is read from the JWT `exp` claim when present; otherwise a conservative default TTL is used. |
| API versions | `v2` (stable, partial) and `v3-preview` (current, complete). The provider standardises on **`v3-preview`**. |
| Health/info | `GET /manifold-api/v2` → `{product_name, product_release}` (used as the cheap auth probe, as in the reference Go client). |
| VM resource | The VM is the **`instance`** object: `/v3-preview/cloud/instance`. |
| Instantiate | `PATCH /v3-preview/cloud/template/{id}/instantiate`, body `{name, data, disk_copy, hold}` → `{instance: <id>}`. |
| VM delete | There is **no** `DELETE /instance/{id}`. Termination is `PATCH /instance/{id}/action` with `{"action": "terminate"}` (or `terminate-hard`). |
| VM read | `GET /instance/{id}` → `{instance: <LockedInstance>}`. List: `GET /instance` → `{instances: [...]}`. |
| Naming differences | The aspirational Python client used `/cloud/vm`, `/cloud/vnet`, `/cloud/secgroup`; the **real** roots are `instance`, `network`, `security-group`. The provider uses the real paths from the OpenAPI spec. |

### Instance lifecycle states (`STATE`)

`0 INIT, 1 PENDING, 2 HOLD, 3 ACTIVE, 4 STOPPED, 5 SUSPENDED, 6 DONE,
7 (legacy FAILED), 8 POWEROFF, 9 UNDEPLOYED, 10 CLONING, 11 CLONING_FAILURE`.

After instantiation the provider polls until the instance reaches a stable
state: `ACTIVE` (running), or `HOLD` (when `hold = true`), or `POWEROFF`. It
fails fast on `DONE`/`CLONING_FAILURE`/legacy-`FAILED`.

## Auth strategy

Implemented in `internal/client/auth.go`:

1. Credentials (username/password) are sent **once** via HTTP Basic to
   `/manifold-api/login`.
2. The returned bearer token is cached **in memory only**. The password is held
   in memory for re-authentication but is **never** written to logs or state.
3. Expiry is parsed from the JWT `exp` claim. Before each request, if the token
   is within a safety window of expiry (or absent), the client re-authenticates.
4. On any `401`, the client re-authenticates **once** and retries the request a
   single time (`internal/client/retry.go`).
5. All credential fields in the provider schema are marked `Sensitive`. The
   provider prefers environment variables (`HYPERCLOUD_*`).

## Client strategy

The reference `github.com/softiron/manifold-api` Go module published at the time
of writing is an interactive sample (`package main`), **not** a reusable library
suitable for Terraform lifecycle behaviour (no token refresh, no 401 retry,
`InsecureSkipVerify` hard-coded `true`, blocking stdin menu). Rather than vendor
or fight it, the provider ships a **thin, purpose-built internal client** in
`internal/client/` that mirrors its proven request shapes (Basic→Bearer login,
`/v3-preview/cloud/...` paths) while adding the behaviour Terraform needs:

* configurable TLS (opt-in `insecure_skip_verify`, default secure),
* configurable timeout,
* in-memory token cache with proactive refresh,
* single 401 re-auth-and-retry,
* error normalisation into a typed `*APIError` (status + server message),
* credential-safe debug logging via `tflog`.

The client returns typed structs for the stable fields (id, name, state, …) and
keeps the free-form `template`/`user_template` as
`map[string]any` (the spec models these as open objects).

## MVP surface

### Data sources

| Terraform name | Endpoint | Notes |
| --- | --- | --- |
| `hypercloud_system_version` | `GET /v3-preview/cloud/system/version` + `GET /v2` | version string + product name/release |
| `hypercloud_cluster` | `GET /v3-preview/cloud/cluster/{id}` | metadata + host/datastore/network IDs |
| `hypercloud_hosts` | `GET /cluster` → host IDs → `GET /host/{id}` | no clean host-list endpoint; see ambiguities |
| `hypercloud_datastores` | `GET /v3-preview/cloud/datastore` | capacity (`total_mb`/`free_mb`/`used_mb`) |
| `hypercloud_images` | `GET /v3-preview/cloud/image` | optional client-side `name`/`name_regex` filter |
| `hypercloud_templates` | `GET /v3-preview/cloud/template` | optional client-side `name`/`name_regex` filter |
| `hypercloud_networks` | `GET /v3-preview/cloud/network` | optional client-side `name`/`name_regex` filter |
| `hypercloud_security_groups` | `GET /v3-preview/cloud/security-group` | optional client-side `name`/`name_regex` filter |
| `hypercloud_vms` | `GET /v3-preview/cloud/instance` | optional name/state filter |

### Managed resource

`hypercloud_vm` — create a VM from a template via the instantiate API.

Because the instantiate body only accepts `{name, data, disk_copy, hold}`, the
rich schema (`vcpu`, `cpu`, `memory_mb`, `context`, `network`,
`security_groups`, `disk_size_mb`) is **composed into the `data`
template-override string** using HyperCloud template syntax, e.g.:

```
CPU = "2"
VCPU = "2"
MEMORY = "2048"
CONTEXT = [ SSH_PUBLIC_KEY = "..." ]
NIC = [ NETWORK_ID = "7", SECURITY_GROUPS = "0,3" ]
```

A user-supplied raw `data` string is appended last so advanced users can
override anything. CRUD:

* **Create** — instantiate, capture returned instance id, poll to a stable state.
* **Read** — `GET /instance/{id}`; if `404`/`DONE`, remove from state (drift).
* **Update** — `name` is updated in place via `PATCH /instance/{id}/name`, and
  `group_id`/`permissions` via `PATCH /instance/{id}/{ownership,permissions}`;
  only the values that actually changed are sent, so an unrelated update does
  not re-assert ownership. All template-affecting fields (`template_id`,
  `vcpu`, `cpu`, `memory_mb`, `disk_size_mb`, `context`, `network`, `disk`,
  `security_groups`, `data`) carry `RequiresReplace` plan modifiers to
  guarantee idempotency and avoid perpetual diffs (the instantiate API cannot
  re-shape an existing VM in place safely).
* **Delete** — `PATCH /instance/{id}/action {action:"terminate"}` (or
  `terminate-hard`), then poll until `DONE`/absent.
* **Import** — by numeric instance id.

Computed attributes: `id`, `state` (+ human-readable `state_name`),
`group_name`, `nics` (per-interface `network_id`/`ip`/`mac`/…, parsed from the
instance NIC template), `ip_addresses` (the same addresses flattened into one
list, kept for compatibility), `created_at`. Both NIC views are best-effort;
`nics` is the one to use on multi-NIC VMs, because a flat address list cannot
say which interface an address belongs to.

### Additional managed resources

* `hypercloud_network` — `POST /network` (`{cluster, template}`), `GET`,
  `PATCH /network/{id}` (replace template), `PATCH /network/{id}/name`,
  `DELETE`. `name` and `template` update in place; `cluster_id` is
  `RequiresReplace`.
* `hypercloud_security_group` — `POST /security-group`, `GET`,
  `PATCH /security-group/{id}` (replace template), `PATCH /…/rename`,
  `PATCH /…/commit` (run after a template change to propagate rules to members),
  `DELETE`.
* `hypercloud_image` — `POST /image` (`{datastore, enforce_capacity, template}`),
  `GET`, `PATCH /image/{id}` (replace template), `PATCH /image/{id}/name`,
  `PATCH /image/{id}/type`, `DELETE`. `datastore_id`/`enforce_capacity` are
  `RequiresReplace`; `name`, `type`, `template` update in place.

Each of these carries its configuration in a free-form `template` string (the
API contract for create/update is `{template}` plus a couple of typed fields).
The `template` is **write-only**: it is not reconciled from the API on read (the
server echoes a parsed/normalised form), so it is left untouched in state to
avoid perpetual diffs, with the observed value surfaced as the computed
`template_json` attribute. This mirrors the `hypercloud_vm` `data` approach.

### Power state

`hypercloud_vm` exposes an optional, idempotent `desired_power_state` attribute
with the target set {`running`, `poweroff`, `suspended`}. The provider computes
the minimal action sequence to move the VM from its current `STATE` to the
target (e.g. `poweroff → suspended` becomes `resume` then `suspend`), applies
each via `PATCH /instance/{id}/action`, and polls to each intermediate target.
It is reconciled after create and on update; `Read` refreshes the attribute from
the observed state (when the state maps to a managed power state) so external
drift is detected. Leaving it unset means the provider does not manage power.

Other power verbs (`reboot`, `stop`, `undeploy`, `resched`) remain out of scope:
they are momentary actions without a stable declarative target.

## Intentionally excluded from MVP

* `reboot`/`stop`/`undeploy`/`resched` and other momentary `/action` verbs as
  standalone resources (imperative, non-declarative; the idempotent subset is
  covered by `desired_power_state`).
* Snapshot/backup **create + restore** (restore is destructive and stateful).
* `lock`/`unlock`, and reassigning a VM's owning *user*. A VM's group and access
  bits are declarative properties of the object rather than momentary actions,
  so those are modeled as `hypercloud_vm.group_id` and
  `hypercloud_vm.permissions`; changing the owning user is not, because it moves
  an object across tenancy boundaries.
* User password changes, ACL/role assignment, hooks, host
  discover/provision/decommission, service start/stop, cluster node add/remove,
  metal provisioning, marketplace install. These are operational, not
  infrastructure-as-code, and several are one-shot/irreversible.
* Network **address-range** and security-group **rule** management as discrete
  sub-resources (`/network/{id}/address-range`, individual `RULE` objects).
  These currently flow through the free-form `template` body; promoting them to
  first-class nested blocks is a candidate for a future iteration once validated
  against a lab cluster.

## Import strategy

`hypercloud_vm` supports `terraform import hypercloud_vm.x <id>` via
`ImportStatePassthroughID` on the numeric id. Because most schema inputs are
write-only template overrides that the API does not echo back verbatim, an
imported VM populates the computed/observed fields; users then reconcile the
input block to match. This limitation is documented on the resource.

## Testing strategy

* **Unit** (no network): provider config + env-var fallback + sensitive-field
  behaviour; auth login request construction; JWT expiry parsing; error
  normalisation; the `data` template-override builder; VM
  create-request body generation.
* **Mock API** (`httptest.Server`): login, list templates, instantiate, poll,
  terminate; plus failure paths — API errors, missing resources, malformed
  JSON, expired token, single 401 re-auth-and-retry.
* **Acceptance** (`TF_ACC`/`HYPERCLOUD_ACC=1`, real lab cluster): guarded off by
  default, must clean up. See README.

## Known API ambiguities / TODOs

1. **Host listing** — `v3-preview/cloud` exposes `GET /host/{id}` and
   `GET /host/monitoring`, but no `GET /host` collection. `hypercloud_hosts`
   therefore enumerates clusters and resolves their `hosts` id arrays, fetching
   each host. If a first-class host-list endpoint appears, switch to it.
2. **Instantiate override fidelity** — the exact precedence between template
   defaults and the `data` override (merge vs replace, especially for `DISK`)
   is not fully specified in the OpenAPI doc. `disk_size_mb` is emitted as a
   `DISK=[SIZE=...]` override and flagged in docs as needing lab confirmation.
3. **IP exposure** — NIC IPs are embedded in the free-form instance `template`
   (`NIC=[IP=...]`), not a typed field. Extraction is best-effort.
4. **`security-group`** list and create both use `/security-group` (no
   trailing slash); on 2.6.16 the slashed path is a catch-all that returns
   200 with the product banner.
5. **Token TTL** — if a JWT `exp` claim is absent, the client falls back to a
   conservative default; the real server TTL should be confirmed against the
   lab and made configurable if it differs materially.
</content>
</invoke>
