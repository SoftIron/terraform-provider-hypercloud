# Public Export Boundary

This project is developed in a SoftIron-internal repository and published as a
public export. This page documents the boundary so contributors and users
know exactly what is and is not in the public tree.

## What the public tree contains

- Complete provider source (`internal/`, `main.go`) — the published provider
  is built from exactly this code.
- All unit and mock-API tests, plus one opt-in read-only acceptance test.
- User and contributor documentation (`docs/`) and examples (`examples/`).
- Build and release tooling: `Makefile`, GitHub CI workflows, GoReleaser
  configuration, docs templates, and example validation.

## What is intentionally absent

- `softiron-internal/` — SoftIron's destructive lab test suite, lab
  configuration templates, cleanup tooling, and internal CI. These tests
  create and destroy real infrastructure on SoftIron lab clusters and are not
  meaningful (or safe) outside them.
- Internal GitLab CI configuration, export tooling, and review records.
- Any real endpoints, credentials, lab object IDs, or SoftIron-internal
  values. Examples and docs use placeholders exclusively.

Public documentation may state *that* private validation happens (see
[testing/public-validation.md](testing/public-validation.md)) but never
details lab specifics.

## How the boundary is enforced

The export is **allowlist-based**: only named paths are copied from the
internal repository, and the result is scanned for credentials, internal
identifiers, and forbidden file types before it is published.

Makefile targets that depend on internal files exit immediately with an
explanatory message in the public tree.

## For contributors

If your change would add a real hostname, credential, `.tfvars` file, or
anything cluster-specific to the public tree: don't. Use placeholders
(`hypercloud.example.com`, `REPLACE_ME`) and environment variables.
