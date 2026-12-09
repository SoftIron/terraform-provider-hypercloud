# Discover existing infrastructure

Read-only inventory of a HyperCloud cluster: templates, images, networks,
security groups, datastores, hosts, and cluster membership. **Creates
nothing** — use it to find the IDs and names you need before deploying, and
as a safe end-to-end test of connectivity and permissions.

## Prerequisites

- Provider credentials in `HYPERCLOUD_*` environment variables
  (see [examples/provider/](../provider/)).
- An account that can list these object types — objects the account cannot
  see are simply absent from the results.

## Variables

| Name | Default | Purpose |
| --- | --- | --- |
| `cluster_id` | `0` | Which cluster's membership to read |

## Usage

```bash
terraform init
terraform apply    # read-only; approve the (empty) plan
terraform output               # everything
terraform output templates     # just the template list
```

`terraform destroy` removes only the data from state; it never touches the
cluster.

## What to take from the output

- `templates[].id` → `hypercloud_vm.template_id`
- `networks[].id` → `hypercloud_vm.network.network_id`
- `security_groups[].id` → NIC `security_groups`
- `datastores[].id` (type `IMAGE`) → `hypercloud_image.datastore_id`

## Notes

- Results are sorted by ID and are stable between refreshes unless the
  cluster changes.
- Host enumeration reads clusters first (the API has no host-collection
  endpoint), so very large installations see one API call per host.
