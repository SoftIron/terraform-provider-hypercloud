# Deploy a VM from existing infrastructure

The smallest useful deployment: one VM instantiated from a template your
administrator already prepared, with explicit sizing and a "keep it running"
power policy. The VM uses the template's default network configuration.

## What gets created / destroyed

- Created: **one VM**. Nothing else.
- Destroyed by `terraform destroy`: that VM (terminated and confirmed gone).

## Prerequisites

- Provider credentials in `HYPERCLOUD_*` environment variables.
- The exact name of a template (run [examples/discovery](../discovery/) to
  list them).

## Variables

| Name | Required | Default | Purpose |
| --- | --- | --- | --- |
| `template_name` | yes | — | Exact template name |
| `vm_name` | no | `tf-vm-basic` | VM name |
| `vcpu` | no | `1` | Virtual CPUs |
| `memory_mb` | no | `1024` | Memory in MB |

## Usage

```bash
cp terraform.tfvars.example terraform.tfvars   # edit values
terraform init
terraform plan      # expect: 1 to add
terraform apply     # waits until the VM is actually running
terraform output    # id, state, IPs
terraform destroy   # terminates the VM and waits until it is gone
```

## Notes and limitations

- Changing `vcpu`/`memory_mb` later **replaces** the VM (the API cannot
  resize a live VM); the plan will say so. Only `vm_name` and the power state
  change in place.
- If the apply fails with "did not reach a ready state", the VM ID is still
  in state — inspect it in the dashboard, then `terraform destroy`.
- If the template name is ambiguous (duplicate names), the plan fails in
  `one()`; pin the numeric ID instead (see
  [examples/select-and-deploy](../select-and-deploy/)).
