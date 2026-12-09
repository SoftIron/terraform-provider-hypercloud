# Import an existing VM

Adopt a VM that was created outside Terraform (dashboard, HyperShell) without
replacing it. The same workflow applies to `hypercloud_network`,
`hypercloud_security_group`, and `hypercloud_image` — all import by numeric
ID.

## The workflow

```bash
# 0. Find the VM's numeric ID (dashboard, or the hypercloud_vms data source).

# 1. Fill in the real VM's current name and template id:
cp terraform.tfvars.example terraform.tfvars   # edit values

# 2. Import — the resource block in main.tf must already exist:
terraform init
terraform import hypercloud_vm.adopted 4242    # your VM's ID

# 3. THE CRITICAL STEP — read the plan before any apply:
terraform plan
```

Interpreting that plan:

- **`No changes`** — done; the VM is under management.
- **In-place update** (e.g. name) — your configuration differs on an
  updatable field; apply only if you intend to change the real VM.
- **`must be replaced`** — your configuration differs on a
  replacement-forcing field (`template_id`, sizing, NICs, …). **Do not
  apply.** Fix the configuration until replacement disappears. If you set
  `template_id` wrong, `terraform state show hypercloud_vm.adopted` reveals
  the value the provider recovered from the VM.

## Why the resource block is minimal

`vcpu`, `memory_mb`, `context`, `network`, and the other shaping inputs are
write-only template overrides — HyperCloud does not report them back, so
Terraform cannot know the VM "already has" them. Any value you set is treated
as a change, and every one of them forces replacement. For adopted VMs,
manage `name` and `desired_power_state`, and leave the shape to the template
the VM was built from. Full explanation:
[docs/importing-existing-resources.md](../../docs/importing-existing-resources.md).

## Undo

`terraform state rm hypercloud_vm.adopted` detaches the VM from state without
touching the real machine. (`terraform destroy` would terminate it.)
