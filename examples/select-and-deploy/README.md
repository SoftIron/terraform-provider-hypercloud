# Data-source-to-resource workflow

Discovery feeding deployment: find a template (by regex), an existing network
and security group (by exact name), then create a VM from the selected
**IDs**. The `selected` output shows exactly what discovery chose, so you can
verify before trusting the result.

## When names are dangerous

HyperCloud names are not unique. Every lookup here is wrapped in `one(...)`,
which fails the plan on zero or multiple matches instead of silently picking
one. If duplicates are legitimate at your site (e.g. one network name per
tenant), don't disambiguate with fancier regexes — **pin the numeric ID** in
a variable. IDs are stable and unambiguous; that's why `hypercloud_vm` takes
`template_id`/`network_id`, not names.

## What gets created / destroyed

- Created: one VM. The network and security group are *read*, never managed
  — `terraform destroy` removes only the VM.

## Prerequisites

- Provider credentials in `HYPERCLOUD_*` environment variables.
- An existing network and security group ([discovery](../discovery/) lists
  them).

## Variables

| Name | Required | Purpose |
| --- | --- | --- |
| `template_name_regex` | yes | RE2 regex that must match exactly one template |
| `network_name` | yes | Exact existing-network name |
| `security_group_name` | yes | Exact existing-group name |
| `vm_name`, `vcpu`, `memory_mb` | no | VM identity/sizing |

## Usage

```bash
cp terraform.tfvars.example terraform.tfvars   # edit values
terraform init
terraform plan       # fails here if any lookup is ambiguous — by design
terraform apply
terraform output selected   # confirm what was chosen
terraform destroy
```

## Notes

- Data sources are re-read on every plan; if someone creates a second
  template matching your regex, the next plan fails in `one()` rather than
  switching your VM's base image — but treat that failure as a prompt to pin
  IDs.
- The VM's NIC references are replacement-forcing: repointing the VM at a
  different network/group replaces the VM.
