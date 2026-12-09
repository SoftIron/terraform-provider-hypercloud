# Contributing

Thanks for helping improve the HyperCloud Terraform provider.

## Ground rules

- Be respectful; keep discussion technical.
- Never include real endpoints, credentials, tokens, state files, or
  `.tfvars` in issues, pull requests, or test fixtures. Use placeholders
  (`hypercloud.example.com`) and sanitize logs before attaching them
  ([how](docs/troubleshooting.md#getting-logs--safely)).
- This public repository is an export of a SoftIron-internal repository; see
  [docs/public-export-boundary.md](docs/public-export-boundary.md). Pull
  requests are reviewed and merged upstream, then re-exported.

## Reporting bugs

Include: provider version, Terraform version, HyperCloud version
(`hypercloud_system_version`), a minimal configuration that reproduces the
problem, the plan/apply output, and — for lifecycle bugs — what the object
looked like in the dashboard afterwards. Sanitized `TF_LOG=debug` excerpts
help enormously.

Suspected **security** issues go through [SECURITY.md](SECURITY.md), not the
public issue tracker.

## Development setup

```bash
git clone <this repository>
cd terraform-provider-hypercloud
make build          # requires Go >= 1.26
make test           # unit + mock tests; no cluster needed
```

To run your local build against a real configuration, use a
`dev_overrides` block:

```hcl
# ~/.terraformrc
provider_installation {
  dev_overrides {
    "softiron/hypercloud" = "/absolute/path/to/your/checkout"
  }
  direct {}
}
```

With dev overrides active, skip `terraform init` and run
`terraform plan/apply` directly (Terraform prints a warning that overrides
are in use — that is expected).

## Before you open a pull request

```bash
make verify              # gofmt check, go vet, all tests, example fmt
make docs                # regenerate docs if you changed schemas/templates
make validate-examples   # if you touched examples
make security            # if you touched dependencies or the client
```

Requirements:

- New behavior comes with tests. Client behavior is tested against the
  `httptest` mock server (see `internal/client/*_test.go` for patterns);
  provider logic (schemas, plan helpers) via unit tests.
- Schema or description changes require regenerated docs (`make docs`) —
  edit the templates under `templates/`, never the generated files under
  `docs/resources/` and `docs/data-sources/`.
- Examples must pass `terraform fmt` and `terraform validate`
  (`make validate-examples` enforces both).
- Follow the existing code style; comments explain *why*, not *what*.
- Do not add new resource types or imperative operations without discussing
  scope first in an issue — the provider intentionally models a declarative
  subset of the API ([design](docs/design.md)).

## Acceptance tests

`make testacc` runs the read-only acceptance test and needs a real cluster
plus `TF_ACC=1 HYPERCLOUD_ACC=1` and the `HYPERCLOUD_*` connection variables.
It creates nothing. Destructive lifecycle testing is performed privately by
SoftIron; public contributions should rely on the mock layer instead.

## Release checks

`make production-readiness` runs every public-safe gate (formatting, vet,
tests, build, docs, examples, security scanners).
