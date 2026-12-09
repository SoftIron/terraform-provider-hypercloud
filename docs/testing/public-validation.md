# Public Validation

What is tested in this repository, how to run it, and where its boundaries
are.

## Test layers in this repository

**Unit tests** (`make test-unit`) — schema validity for every resource and
data source, plan-helper logic (template override builder, name filters,
import default recovery), and configuration resolution (env-var fallbacks,
invalid values).

**Mock API tests** (`make test-mock`) — the API client exercised against a
local `httptest` server: authentication (Basic → bearer, token caching,
proactive refresh, 401 re-auth-and-single-retry), endpoint validation,
redirect refusal, error normalization and secret redaction, 404/4xx/5xx
handling, malformed JSON, request path/payload shapes for every CRUD call,
flexible number/string decoding, and all polling loops (VM stable/state/gone,
image ready with named and numeric states, network/security-group/image gone,
transient-error tolerance, non-retryable fail-fast, context
cancellation/timeout).

No test in this repository contacts a real cluster unless you explicitly opt
in (below). Credentials in tests are fake.

**Read-only acceptance test** (opt-in) — one live smoke test that reads the
system version and creates nothing:

```bash
export TF_ACC=1 HYPERCLOUD_ACC=1
export HYPERCLOUD_ENDPOINT=... HYPERCLOUD_USERNAME=... HYPERCLOUD_PASSWORD=...
make testacc
```

**Example validation** (`make validate-examples`) — every example scenario is
`terraform fmt`-checked and `terraform validate`d against the locally built
provider binary, so examples cannot drift from the real schema.

**Release gates** (`make production-readiness`) — all of the above plus docs
generation check and security scanners, in one command.

## What is validated privately

SoftIron runs additional **destructive lifecycle validation** against
disposable lab clusters before releases: real create/update/import/destroy
cycles for managed resources, destroy-ordering with attached dependencies,
and cleanup verification. Those tests create and delete real infrastructure,
require SoftIron lab environments, and are therefore not part of this public
repository.

What this means for you: the mock tests pin the provider's behavior against
the API contract as SoftIron documents it, and the private validation checks
that contract against real clusters. If you observe a real cluster behaving
differently from the documented lifecycle, that is a bug report we want.

## Continuous integration

Public CI (GitHub Actions) runs on every push and pull request:

- formatting (`gofmt`), `go vet`, build, unit + mock tests
- documentation generation check
- `terraform fmt` + `terraform validate` for all examples
- `govulncheck`, `gosec`, and gitleaks secret scanning

Destructive tests are never wired into public CI.
