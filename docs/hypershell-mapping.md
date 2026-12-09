# HyperShell → Manifold API → Terraform mapping

Behavioural coverage inventory. The HyperShell PowerShell module and the bundled
Python client (`manifold-api-scripts/modules/`) are treated as the *behavioural
reference*; the authoritative endpoints come from `swagger.json`
(`basePath: /manifold-api`, version family **`v3-preview`**).

**Classification legend**

* **config** — provider configuration / auth
* **DS** — Terraform data source (read-only)
* **R** — managed resource (CRUD) — *MVP*
* **R(next)** — managed resource, deferred to next iteration
* **exclude** — imperative/one-shot/non-idempotent; not modelled as a resource
* **action(future)** — candidate for a future Terraform *action* or a guarded
  idempotent attribute

HTTP verbs/paths omit the `/manifold-api/v3-preview/cloud` prefix unless noted.

## Authentication

| HyperShell / Python concept | Endpoint | Method | Input | Output | Class |
| --- | --- | --- | --- | --- | --- |
| `Connect-Cloud` / `login()` | `/manifold-api/login` | GET (Basic) | user, password | `{token, refresh_token}` | **config** |
| auth probe / `test_authentication()` | `/manifold-api/v2` | GET | bearer | `{product_name, product_release}` | **config** |

## System / cluster / hosts

| Reference | Endpoint | Method | Input | Output | Class |
| --- | --- | --- | --- | --- | --- |
| `Get-CloudSystemVersion` / `get_system_version()` | `/system/version` | GET | — | `{version}` | **DS** `hypercloud_system_version` |
| `Get-CloudSystemConfig` / `get_system_config()` | `/system/config` | GET | — | config object | DS(next) |
| `Get-CloudCluster` / cluster list | `/cluster`, `/cluster/{id}` | GET | id | cluster + host/ds/net ids | **DS** `hypercloud_cluster` |
| `Get-CloudHost` / `list_hosts()` | `/host/{id}`, `/host/monitoring` | GET | id | host + share/monitoring | **DS** `hypercloud_hosts` (via cluster→ids) |
| `Get-CloudZone` / `list_zones()` | `/zone`, `/zone/{id}` | GET | id | zone | DS(next) |
| `Get-CloudSystemStatus` | `/system/status`* | GET | — | status | exclude (monitoring) |

\* not present in current spec; documented ambiguity.

## Templates

| Reference | Endpoint | Method | Input | Output | Class |
| --- | --- | --- | --- | --- | --- |
| `Get-CloudTemplate` / `list_templates()` | `/template` | GET | filter | `{template:[…]}` | **DS** `hypercloud_templates` |
| `Get-CloudTemplate -Id` / `get_template_details()` | `/template/{id}` | GET | id, decrypt | template | **DS** (by-id lookup) |
| `Invoke-CloudTemplate` / `instantiate_vm_from_template()` | `/template/{id}/instantiate` | PATCH | name, data, disk_copy, hold | `{instance:id}` | **R** `hypercloud_vm` (Create) |
| `New-CloudTemplate` / `create_template()` | `/template` | POST | template body | template | R(next) |
| `Set-CloudTemplate` / `update_template()` | `/template/{id}` | PATCH | template body | — | R(next) |
| `Remove-CloudTemplate` / `delete_template()` | `/template/{id}` | DELETE | id | — | R(next) |
| `Copy-CloudTemplate` / `clone_template()` | `/template/{id}/clone` | POST | name | new id | exclude (imperative copy) |
| `Lock/Unlock-CloudTemplate` | `/template/{id}/lock`\|`/unlock` | PATCH | level | — | exclude |
| rename/chown/chmod | `/template/{id}/{name,ownership,permissions}` | PATCH | … | — | exclude (would cause drift vs IaC) |

## Instances (VMs)

| Reference | Endpoint | Method | Input | Output | Class |
| --- | --- | --- | --- | --- | --- |
| `Get-CloudVm` / `list_instances()` | `/instance` | GET | instance, state, extended | `{instances:[…]}` | **DS** `hypercloud_vms` |
| `Get-CloudVm -Id` / `get_instance_details()` | `/instance/{id}` | GET | id, decrypt | `{instance}` | **R** `hypercloud_vm` (Read) |
| `New-CloudVm` / `create_instance()` | `/instance` | POST | full VM body | `{instance}` | R (alt create path; MVP uses instantiate) |
| `Remove-CloudVm` / via action | `/instance/{id}/action` | PATCH | `{action:"terminate"}` | — | **R** `hypercloud_vm` (Delete) |
| rename | `/instance/{id}/name` | PATCH | name | — | **R** (in-place Update) |
| `Start/Suspend/Resume-CloudVm` | `/instance/{id}/action` | PATCH | action enum | — | **R** `hypercloud_vm.desired_power_state` (idempotent subset) |
| resize | `/instance/{id}/size` | PATCH | cpu/vcpu/memory | — | exclude MVP (RequiresReplace instead) |
| move | `/instance/{id}/move` | PATCH | host/ds | — | exclude (imperative) |
| (re)deploy / recover / undeploy | `/instance/{id}/{deploy,recover}` , action | PATCH | … | — | exclude |
| attach/detach disk | `/instance/{id}/disk`, `/disk/{disk}` | POST/DELETE | disk | — | R(next) sub-resource |
| resize disk | `/instance/{id}/disk/{disk}/size` | PATCH | size | — | exclude MVP |
| attach/detach NIC | `/instance/{id}/nic`, `/nic/{nic}` | POST/DELETE | nic | — | R(next) sub-resource |
| NIC security-group attach/detach | `/instance/{id}/nic/{nic}/security-group[/{g}]` | POST/DELETE | group | — | R(next) |
| snapshot create/delete/revert | `/instance/{id}/snapshot…` | POST/DELETE/PATCH | … | — | **exclude** (revert destructive) |
| disk snapshot create/revert/delete | `/instance/{id}/disk/{d}/snapshot…` | POST/PATCH/DELETE | … | — | **exclude** |
| schedule actions | `/instance/{id}/schedule…` | POST/PATCH/DELETE | … | — | exclude (cron-like, imperative) |
| ownership (group) | `/instance/{id}/ownership` | PATCH | group | — | **R** `hypercloud_vm.group_id` (in-place Update) |
| ownership (user) | `/instance/{id}/ownership` | PATCH | user | — | exclude (cross-tenant reassignment) |
| permissions | `/instance/{id}/permissions` | PATCH | perms | — | **R** `hypercloud_vm.permissions` (in-place Update) |
| lock/unlock | `/instance/{id}/{lock,unlock}` | PATCH | … | — | exclude (imperative coordination) |
| vnc | `/instance/{id}/vnc` | POST | — | url | exclude (ephemeral) |
| update user template | `/instance/{id}/template` | PATCH | template, merge | — | exclude MVP (drift risk) |

## Images

| Reference | Endpoint | Method | Class |
| --- | --- | --- | --- |
| `Get-CloudImage` / `list_images()` | `/image`, `/image/{id}` | GET | **DS** `hypercloud_images` |
| `New/Set/Remove-CloudImage` | `/image`, `/image/{id}` | POST/PATCH/DELETE | **R** `hypercloud_image` |
| clone / enable / persistent / type | `/image/{id}/…` | POST/PATCH | exclude/R(next) |
| snapshot revert/flatten/delete | `/image/{id}/snapshot…` | PATCH/DELETE | **exclude** |
| lock/unlock/rename/chown/chmod | `/image/{id}/…` | PATCH | exclude |

## Networks / routers / security groups

| Reference | Endpoint | Method | Class |
| --- | --- | --- | --- |
| `Get-CloudVNet` / `list_networks()` | `/network`, `/network/{id}` | GET | **DS** `hypercloud_networks` |
| `New/Set/Remove-CloudVNet` | `/network`, `/network/{id}` | POST/PATCH/DELETE | **R** `hypercloud_network` |
| address range add/update/free | `/network/{id}/address-range…` | POST/PATCH/DELETE | R(next) sub-resource |
| reserve/hold/release/recover | `/network/{id}/…` | POST/PATCH | exclude (imperative) |
| network template instantiate | `/network/template/{id}/instantiate` | PATCH | exclude MVP |
| `Get-CloudVRouter` / `list_routers()` | `/router`, `/router/{id}` | GET | DS(next) |
| router CRUD + attach/detach | `/router…` | POST/PATCH/DELETE | R(next) |
| `Get-CloudSecGroup` / `list_security_groups()` | `/security-group/` (list), `/security-group/{id}` | GET | **DS** `hypercloud_security_groups` |
| `New/Set/Remove-CloudSecGroup` | `/security-group`, `/security-group/{id}` | POST/PATCH/DELETE | **R** `hypercloud_security_group` |
| secgroup commit/clone/chmod/chown/rename | `/security-group/{id}/…` | PATCH/POST | exclude/R(next) |

## Storage (datastores / disks / backups)

| Reference | Endpoint | Method | Class |
| --- | --- | --- | --- |
| `Get-CloudDatastore` / `list_datastores()` | `/datastore`, `/datastore/{id}` | GET | **DS** `hypercloud_datastores` |
| datastore enable / CRUD | `/datastore/{id}/enable`, … | PATCH/POST/DELETE | R(next)/exclude |
| disks list/CRUD/resize/clone | `/disk…` (per spec) | … | R(next) |
| backup create/restore/delete | `/backup…` | POST/PATCH/DELETE | **exclude** (restore destructive) |

## Users / groups / ACL / accounting

| Reference | Endpoint | Method | Class |
| --- | --- | --- | --- |
| `Get-CloudUser` / `list_users()` | `/user`, `/user/{id}` | GET | DS(next) |
| group read | `/group` (list), `/group/{id}` | GET | **DS** `hypercloud_group` (exact single match, by name or ID) |
| user/group CRUD | `/user`,`/group` | POST/PATCH/DELETE | R(next) |
| password change / quota / role / ACL | `/user/{id}/…`, `/acl` | PATCH/POST | **exclude** (secret-bearing / imperative) |
| accounting / showback / monitoring | `/instance/accounting`, `/…/monitoring` | GET | exclude (telemetry, not IaC) |

## Metal / market / hooks / snapper

| Reference | Endpoint | Class |
| --- | --- | --- |
| metal host/server provision/power/ipmi/os | `/metal/…` | **exclude** (hardware lifecycle, one-shot) |
| marketplace browse/install | `/market…`, `/market-app…` | exclude MVP (install is imperative) |
| hooks | `/hook…` | **exclude** (arbitrary side-effecting) |
| snapper snapshot/restore/schedule | `/…snapshot…` | **exclude** (restore destructive) |

---

### Summary of shipped surface

* **Shipped DS:** system_version, cluster, hosts, datastores, images, templates,
  networks, security_groups, vms, group.
* **Shipped R:**
  * `hypercloud_vm` — instantiate-based create, action-based delete, in-place
    rename, RequiresReplace for template-shaping inputs, idempotent
    `desired_power_state` ({running, poweroff, suspended}), import by id.
  * `hypercloud_network` — create/read/update/delete + rename; `cluster_id`
    RequiresReplace; free-form `template` body.
  * `hypercloud_security_group` — create/read/update/delete + rename + commit;
    free-form rules `template` body.
  * `hypercloud_image` — create/read/update/delete + rename + change-type;
    `datastore_id`/`enforce_capacity` RequiresReplace; free-form `template` body.
* **Next candidates:** network address-range and security-group rule management
  as first-class nested blocks; virtual routers; users/groups; zones; disks.
* Everything destructive, secret-bearing, hardware-touching, or non-idempotent
  is excluded by design.
</content>
