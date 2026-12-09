# Terraform Provider for SoftIron HyperCloud

A Terraform provider that manages SoftIron HyperCloud infrastructure — virtual
machines, virtual networks, security groups, and images — through the
HyperCloud Manifold API. Built on the HashiCorp Terraform Plugin Framework.

## Status

**Beta.** The VM lifecycle (create from template, rename, power management,
import, destroy) is validated against real HyperCloud clusters. The network,
security group, and image resources implement full lifecycles with mock-API
test coverage; SoftIron performs additional private lab validation before each
release. Review [known limitations](docs/known-limitations.md) before
production use. There are no compatibility guarantees before v1.0.

## What the provider manages

| Kind | Name | Purpose |
| --- | --- | --- |
| Resource | `hypercloud_vm` | VM instantiated from a template; sizing, context, NICs, power state |
| Resource | `hypercloud_network` | Virtual network (driver, bridge, address ranges via template body) |
| Resource | `hypercloud_security_group` | Firewall rule set applied to VM NICs |
| Resource | `hypercloud_image` | OS/CD-ROM/datablock image in a datastore |
| Data source | `hypercloud_system_version` | Platform version (also an auth smoke test) |
| Data source | `hypercloud_cluster` | One cluster's hosts/datastores/networks |
| Data source | `hypercloud_hosts` | Compute hosts |
| Data source | `hypercloud_datastores` | Datastores with capacity |
| Data source | `hypercloud_images` | Images |
| Data source | `hypercloud_templates` | VM templates |
| Data source | `hypercloud_networks` | Virtual networks |
| Data source | `hypercloud_security_groups` | Security groups |
| Data source | `hypercloud_vms` | Existing VMs |

The provider deliberately exposes a **declarative subset** of the Manifold
API. Imperative one-shot operations (snapshot restore, lock/unlock, password
changes, hooks, bare-metal provisioning, disk/NIC hot-attach) are excluded by
design — see [docs/design.md](docs/design.md) and
[docs/known-limitations.md](docs/known-limitations.md).

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.0 (or OpenTofu)
- Network access to a HyperCloud Manifold API endpoint and valid credentials
- [Go](https://go.dev/dl/) >= 1.26 — only if building from source

## Installation

Once published to the Terraform Registry:

```hcl
terraform {
  required_providers {
    hypercloud = {
      source  = "softiron/hypercloud"
      version = "~> 0.1"
    }
  }
}
```

To build from source instead:

```bash
make build            # produces ./terraform-provider-hypercloud
make install-local    # installs into ~/.terraform.d/plugins for local use
```

## Authentication

The provider logs in with HTTP Basic against the Manifold `login` endpoint,
receives a short-lived bearer token, caches it **in memory only**, refreshes it
proactively, and re-authenticates once on HTTP 401. Passwords and tokens are
never written to logs or Terraform state.

Configure via environment variables (recommended — secrets stay out of `.tf`
files and state):

```bash
export HYPERCLOUD_ENDPOINT="https://hypercloud.example.com"
export HYPERCLOUD_USERNAME="terraform-svc"
export HYPERCLOUD_PASSWORD="..."     # from your secret manager
```

```hcl
provider "hypercloud" {}   # reads HYPERCLOUD_* environment variables
```

All provider arguments and their environment variables are described in
[docs/provider-configuration.md](docs/provider-configuration.md). TLS
verification is on by default; `insecure_skip_verify` exists **only** for
isolated labs with self-signed certificates
([details](docs/authentication.md)).

## Minimal example

```hcl
data "hypercloud_templates" "base" {
  name = "ubuntu-22.04"
}

resource "hypercloud_vm" "web" {
  name        = "web-01"
  template_id = one(data.hypercloud_templates.base.templates).id
  vcpu        = 2
  memory_mb   = 2048
}

output "web_ips" {
  value = hypercloud_vm.web.ip_addresses
}
```

## A realistic stack

Managed network + security group + VM, with destroy ordering handled by
references:

```hcl
resource "hypercloud_network" "app" {
  name = "app-net"
  template = <<-EOT
    VN_MAD = "bridge"
    BRIDGE = "br0"
    AR = [ TYPE = "IP4", IP = "10.20.0.10", SIZE = "50" ]
  EOT
}

resource "hypercloud_security_group" "app" {
  name = "app-sg"
  template = <<-EOT
    RULE = [ PROTOCOL = "TCP", RULE_TYPE = "inbound", RANGE = "22,443" ]
    RULE = [ PROTOCOL = "ICMP", RULE_TYPE = "inbound" ]
  EOT
}

resource "hypercloud_vm" "app" {
  name        = "app-01"
  template_id = one(data.hypercloud_templates.base.templates).id
  vcpu        = 2
  memory_mb   = 4096

  network {
    network_id      = hypercloud_network.app.id
    security_groups = [hypercloud_security_group.app.id]
  }
}
```

The complete, runnable version (with variables, outputs, and a README) is
[examples/infrastructure-stack/](examples/infrastructure-stack/). All example
scenarios are indexed in [examples/README.md](examples/README.md).

## Importing existing infrastructure

Every resource imports by its numeric ID:

```bash
terraform import hypercloud_vm.web 4242
```

The provider recovers the VM's `template_id` and defaults during import so a
matching configuration plans clean. Always run `terraform plan` after import
and before any apply — the [import guide](docs/importing-existing-resources.md)
explains how to reconcile without triggering a replacement.

## Testing

```bash
make test      # unit + mock-API tests; no cluster required
make verify    # gofmt check, go vet, tests, example formatting
make security  # gosec / govulncheck / gitleaks (when installed) + go mod verify
make production-readiness  # every public-safe release gate
```

Read-only acceptance tests against a real cluster are opt-in
(`TF_ACC=1 HYPERCLOUD_ACC=1 make testacc`). Destructive lifecycle validation is
performed privately by SoftIron and is not part of this repository — see
[docs/testing/public-validation.md](docs/testing/public-validation.md).

## Security

- Prefer environment variables for credentials; never commit them or hardcode
  them in `.tf` files.
- Terraform **state contains resource metadata and anything you put in
  `context`/`template` bodies** — treat state as sensitive and use an
  encrypted backend. Do not put passwords in `context`; inject SSH public keys.
- `insecure_skip_verify` disables TLS verification and is for isolated labs
  only.
- Vulnerability reporting: see [SECURITY.md](SECURITY.md).

## Known limitations (summary)

- VM sizing (`vcpu`, `memory_mb`, `context`, NICs, disks, …) **forces
  replacement**; the instantiate API cannot reshape a running VM. Only `name`,
  `group_id`, `permissions` and `desired_power_state` update in place.
- `ip_addresses` flattens every NIC's addresses into one list and cannot say
  which interface an address belongs to; on multi-NIC VMs use `nics` and select
  by `network_id`.
- `group_id` takes a numeric GID; resolve one from a name with the
  `hypercloud_group` data source. Group/user *administration* is not modeled.
- Network/security-group/image configuration uses free-form HyperCloud
  `template` bodies that are write-only: external edits to them are not
  detected as drift (`template_json` exposes the observed value).
- No disk/NIC hot-attach, snapshots, or user/tenant administration.

The full list, with reasons: [docs/known-limitations.md](docs/known-limitations.md).

## Documentation

- [Getting started](docs/getting-started.md)
- [Authentication](docs/authentication.md) · [Provider configuration](docs/provider-configuration.md)
- [Infrastructure concepts](docs/infrastructure-concepts.md) · [Resource lifecycle](docs/resource-lifecycle.md)
- [Importing existing resources](docs/importing-existing-resources.md)
- [Troubleshooting](docs/troubleshooting.md) · [Known limitations](docs/known-limitations.md)
- Resource & data source reference: [docs/resources/](docs/resources/), [docs/data-sources/](docs/data-sources/)

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Bug reports with sanitized
`TF_LOG=debug` output (see [troubleshooting](docs/troubleshooting.md)) are
especially useful.

## License

See [LICENSE](LICENSE).
