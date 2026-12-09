# Examples

Runnable, public-safe example scenarios. Every scenario has its own README,
uses variables for environment-specific values, contains no credentials, and
passes `terraform fmt` and `terraform validate` against the current provider
schema (enforced in CI by `make validate-examples`).

Recommended order:

| Scenario | What it shows |
| --- | --- |
| [provider/](provider/) | Minimal provider configuration with environment-variable credentials |
| [discovery/](discovery/) | Read-only inventory: templates, images, networks, security groups, datastores, hosts — find the IDs you need |
| [vm-basic/](vm-basic/) | Smallest useful VM from an existing template |
| [select-and-deploy/](select-and-deploy/) | Data sources feeding a resource: discover by name, deploy by ID |
| [vm-network-security/](vm-network-security/) | VM on a managed network with a managed security group, with safe destroy ordering |
| [infrastructure-stack/](infrastructure-stack/) | The full managed stack: network + security groups + VMs + outputs |
| [vm-fleet/](vm-fleet/) | Multiple VMs with `for_each` and stable keys |
| [vm-multi-nic-storage/](vm-multi-nic-storage/) | Two NICs and many disks per node: selecting an address by `network_id`, `disk` blocks, `template_json`, `group_id`/`permissions` |
| [module-pattern/](module-pattern/) | Wrapping the provider in a small reusable module |
| [import/](import/) | Adopting an existing VM without replacing it |

The `resources/` and `data-sources/` directories contain the short snippets
embedded in the [reference documentation](../docs/) by the docs generator;
they are fragments, not standalone configurations.

Credentials for every scenario come from the environment:

```bash
export HYPERCLOUD_ENDPOINT="https://hypercloud.example.com"
export HYPERCLOUD_USERNAME="terraform-svc"
export HYPERCLOUD_PASSWORD="..."
```
