# Reusable module pattern

A small, understandable module (`modules/hypercloud-vm`) that wraps
`hypercloud_vm` behind a clean interface: template lookup by name,
contextualized hostname and SSH key, optional network attachment, sensible
timeouts. The root configuration instantiates it twice with different sizing.

This demonstrates *how to wrap the provider cleanly* — it is intentionally
not a production-grade module with every knob exposed.

## What gets created / destroyed

- Created: two VMs (`<prefix>-web`, `<prefix>-worker`).
- Destroyed by `terraform destroy`: both VMs.

## Prerequisites

- Provider credentials in `HYPERCLOUD_*` environment variables.
- A template name; optionally your SSH public key.

## Usage

```bash
cp terraform.tfvars.example terraform.tfvars   # edit values
terraform init
terraform plan     # expect: 2 to add
terraform apply
terraform output
terraform destroy
```

## Design notes worth copying

- The module accepts a **template name** and resolves it internally with
  `one(...)`, so an ambiguous or missing template fails the plan rather than
  deploying the wrong image.
- `network_id = null` (the default) attaches nothing and lets the template's
  own networking apply; setting it adds a NIC with optional security groups
  via a `dynamic` block.
- `extra_context` is merged after the module's own keys so callers can
  override — but remember context lives in Terraform state: no secrets.
- Remember that changing `vcpu`/`memory_mb` on a module instance **replaces**
  that VM (provider-level behavior; the plan shows it).
