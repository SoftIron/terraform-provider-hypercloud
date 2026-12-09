# VM with networking and security

A VM attached to a **Terraform-managed** network and protected by a
**Terraform-managed** security group. The NIC references both by ID, so
Terraform creates them first and — on destroy — removes the VM before the
network and group it depends on. No manual ordering needed.

To attach to *existing* networks/groups instead, look them up with the
`hypercloud_networks` / `hypercloud_security_groups` data sources (see
[examples/select-and-deploy](../select-and-deploy/)) and use those IDs in the
`network` block.

## What gets created / destroyed

- Created: one virtual network, one security group, one VM.
- Destroyed by `terraform destroy`: all three, VM first. If the network still
  has leases from VMs outside this configuration, the destroy fails loudly
  rather than orphaning the network — remove those VMs first.

## Prerequisites

- Provider credentials in `HYPERCLOUD_*` environment variables.
- A template name, and the correct host **bridge** name for your site
  (`VN_MAD = "bridge"` networks must reference a bridge that exists on the
  hosts — your administrator knows it).
- An IPv4 range that is actually free at your site.

## Variables

| Name | Required | Default | Purpose |
| --- | --- | --- | --- |
| `template_name` | yes | — | Template to instantiate |
| `name_prefix` | no | `tf-app` | Naming for all three objects |
| `cluster_id` | no | `0` | Cluster for the network |
| `bridge` | no | `br0` | Host bridge backing the network |
| `network_start_ip` | no | `10.20.0.10` | First IP of the address range |
| `network_size` | no | `50` | Addresses in the range |
| `vcpu`, `memory_mb` | no | `2`, `2048` | VM sizing |

## Usage

```bash
cp terraform.tfvars.example terraform.tfvars   # edit values
terraform init
terraform plan     # expect: 3 to add
terraform apply
terraform output
terraform destroy
```

## Notes and limitations

- The network and security group bodies are free-form HyperCloud template
  syntax; edits made in the dashboard are **not** detected as drift
  (see [known limitations](../../docs/known-limitations.md)).
- Changing the security group's rules updates in place and re-commits the
  rules to member VMs. Changing the network's `template` replaces its
  API-side template body wholesale.
- Changing the VM's NIC block **replaces the VM** — attachments cannot be
  changed on a live VM.
