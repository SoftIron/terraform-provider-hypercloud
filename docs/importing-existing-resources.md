# Importing Existing Resources

Bring resources created outside Terraform (dashboard, HyperShell, scripts)
under Terraform management without recreating them.

## Import format

Every resource imports by its **numeric HyperCloud ID**:

```bash
terraform import hypercloud_vm.web 4242
terraform import hypercloud_network.app 17
terraform import hypercloud_security_group.app 9
terraform import hypercloud_image.base 31
```

Find IDs with the matching data source (`hypercloud_vms`,
`hypercloud_networks`, …) or in the HyperCloud dashboard.

## The safe workflow

1. **Write the resource block first.** Terraform refuses to import into a
   resource that is not in configuration. Start minimal — for a VM, `name` and
   `template_id`; for the others, `name` (plus `datastore_id` for images).
2. **Import:** `terraform import hypercloud_vm.web 4242`.
3. **Plan:** `terraform plan`. This is the critical step.
4. Read the plan:
   - `No changes` — done.
   - In-place updates (e.g. name) — Terraform will adjust the object to match
     your configuration; apply if that is what you want.
   - **`must be replaced`** — your configuration does not match the real
     object on a replacement-forcing attribute. Do **not** apply. Fix the
     configuration and re-plan until replacement disappears.

Never run `terraform apply` after an import without reading the plan.

## VM specifics

The provider recovers `template_id` from the VM's metadata during import and
backfills the `hold`/`disk_copy`/`terminate_hard` defaults, so the first plan
does not propose replacement just because of the import itself.

However, most VM inputs (`vcpu`, `cpu`, `memory_mb`, `disk_size_mb`,
`context`, `network`, `security_groups`, `data`) are write-only template
overrides that the API does not echo back. After import they are unset in
state, which means:

- **Leave them out of the configuration** and the plan stays clean; or
- **Set them** and the plan proposes replacement (they are
  replacement-forcing). Only do this if replacing the VM is acceptable.

Practical rule: for imported VMs, manage `name` and `desired_power_state` and
leave sizing to the template it was created from.

## Network / security group / image specifics

The free-form `template` body is empty in state after import. The observed
server-side value is visible in the computed `template_json` attribute
(`terraform state show hypercloud_network.app`). If you want Terraform to
manage the body, translate `template_json` back into template syntax in your
configuration, plan, and check that the only proposed change is the template
update you expect — remember template updates use replace semantics
(`NAME` + your body becomes the entire template).

## Verifying an import

```bash
terraform state show hypercloud_vm.web   # inspect captured attributes
terraform plan                            # must not propose replacement
```

If an import went wrong, `terraform state rm hypercloud_vm.web` detaches the
resource from state without touching the real object, and you can retry.
