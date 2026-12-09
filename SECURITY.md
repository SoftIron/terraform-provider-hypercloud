# Security Policy

## Reporting a vulnerability

Report suspected vulnerabilities in this provider privately to
**security@softiron.com**. Include the provider version, a description, and
reproduction steps if possible. Please do not open public issues for
security reports; we will coordinate a fix and disclosure timeline with you.

## Supported versions

Security fixes are applied to the latest release. There are no long-term
support branches before v1.0.

## Security model

**Credentials.** The provider authenticates with username/password over
HTTPS, exchanges them for a short-lived bearer token, and keeps the token in
memory only. Passwords and tokens are never written to logs, disk, or
Terraform state. API error messages are sanitized to redact `Authorization`
headers and password/token values. The `password` provider argument is marked
sensitive.

**TLS.** Certificate verification is on by default with TLS 1.2 minimum, and
redirects are never followed. `insecure_skip_verify` is an explicit opt-in
for isolated labs; it logs a warning when active and must never be used
against production clusters.

**Terraform state.** State contains resource IDs, names, IP addresses, and —
important — **everything you put in free-form fields** (`hypercloud_vm.context`,
`hypercloud_vm.data`, and `template` bodies). The provider cannot distinguish
your secret values from configuration. Therefore:

- Never put passwords or private keys in `context`/`data`/`template`. Inject
  SSH **public** keys; have instances fetch secrets at boot from a secret
  manager.
- Treat state as sensitive: use an encrypted, access-controlled backend.
- Never commit `terraform.tfstate` or `.tfvars` files (this repository's
  `.gitignore` enforces that for the codebase itself).

**Blast-radius controls in the provider.** All destructive operations target
numeric IDs (never names); deletes verify the object is actually gone;
security-group rule changes that fail to propagate to member VMs fail the
apply rather than reporting success.

## Dependency and release hygiene

CI runs `govulncheck`, `gosec`, and gitleaks secret scanning on every change,
and builds with the latest patched Go toolchain. Before each release,
maintainers run `make production-readiness`, which includes the security
scanners. Each release's checksum file is GPG-signed.
