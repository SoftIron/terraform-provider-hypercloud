# Multiple VMs with for_each

A small fleet deployed with `for_each` over a **map with stable keys**. Each
member gets a unique name derived from its key and its own sizing.

## Why a map, not count

With `count`, VMs are identified by list index. Remove the first element and
every subsequent VM is renumbered — Terraform then wants to **replace
machines that did not change**. With `for_each` over a map:

- adding `web-3` creates exactly one VM;
- removing `cache` destroys exactly that VM;
- changing `web-2`'s sizing replaces only `web-2` (sizing is
  replacement-forcing in this provider — the plan shows it).

Keep keys stable for the life of the machine; renaming a key is a
destroy-and-recreate of that member (or a `terraform state mv` if you must).

## What gets created / destroyed

- Created: one VM per entry in `var.fleet` (default: 3).
- Destroyed by `terraform destroy`: the whole fleet. Removing single entries
  from the map destroys just those members on the next apply.

## Prerequisites

Provider credentials in `HYPERCLOUD_*` environment variables, and a template
name.

## Usage

```bash
cp terraform.tfvars.example terraform.tfvars   # edit values
terraform init
terraform plan     # expect: one add per fleet entry
terraform apply
terraform output fleet
terraform destroy
```

Target a single member if needed:

```bash
terraform plan -target='hypercloud_vm.fleet["web-2"]'
```

## Notes

- All members share one template lookup; `one()` fails the plan if the
  template name is ambiguous.
- Fleet-wide context changes (the `context` map) are replacement-forcing —
  rolling them across a large fleet means replacing every VM; plan
  accordingly (consider `-target` for canaries).
