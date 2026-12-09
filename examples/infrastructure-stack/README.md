# Managed infrastructure stack

The strongest fully-managed stack the provider currently supports: a shared
network, two tiered security groups (web open to 80/443, app reachable only
from the stack's own network), and a VM per tier with SSH keys injected via
contextualization. Every relationship is a Terraform reference, so create and
destroy ordering is automatic.

```
hypercloud_network.stack ──┬──▶ hypercloud_vm.web ◀── security_group.web
                           └──▶ hypercloud_vm.app ◀── security_group.app
```

## What gets created / destroyed

- Created: 1 network, 2 security groups, 2 VMs.
- Destroyed by `terraform destroy`: everything, VMs first. Deletion is
  verified — a network with lingering leases or an attached group fails the
  destroy instead of being silently orphaned.

## Prerequisites

- Provider credentials in `HYPERCLOUD_*` environment variables.
- A template name, your site's bridge name, a free IPv4 range, and your SSH
  **public** key.
- The template must support HyperCloud contextualization for
  `SSH_PUBLIC_KEY`/`SET_HOSTNAME` to take effect (standard cloud images do).

## Variables

See `variables.tf`; the required ones are `template_name` and
`ssh_public_key`. Everything else has safe defaults you should still review
(`bridge`, `network_start_ip`).

## Usage

```bash
cp terraform.tfvars.example terraform.tfvars   # edit values
terraform init
terraform plan     # expect: 5 to add
terraform apply    # network + groups first, then both VMs in parallel
terraform output
terraform destroy
```

## Notes and limitations

- The app tier's `NETWORK_ID`-scoped rule restricts the app port to VMs on
  the stack network; verify the rule shape matches your HyperCloud version's
  security-group semantics before relying on it as a security boundary.
- `context` values (including the public key) are stored in Terraform state —
  public keys are fine, secrets are not.
- Re-sizing either VM later replaces that VM; rule changes and renames apply
  in place.
