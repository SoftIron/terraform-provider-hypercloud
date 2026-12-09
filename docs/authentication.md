# Authentication

## How it works

1. The provider sends your username and password with HTTP Basic auth to the
   Manifold `login` endpoint over HTTPS.
2. The API returns a short-lived bearer token (a JWT). The provider caches it
   **in memory only** — it is never written to disk, logs, or Terraform state.
3. Every API call carries the token. The provider refreshes it proactively
   shortly before expiry and, if a call still returns HTTP 401, re-authenticates
   once and retries that call once.
4. API error messages are sanitized before display: `Authorization` headers and
   `password`/`token` values are redacted.

The password itself appears in exactly two places: your environment (or
provider configuration, if you insist) and the login request. The provider
never logs it.

## Supplying credentials

**Recommended — environment variables:**

```bash
export HYPERCLOUD_ENDPOINT="https://hypercloud.example.com"
export HYPERCLOUD_USERNAME="terraform-svc"
export HYPERCLOUD_PASSWORD="..."
```

```hcl
provider "hypercloud" {}
```

In CI, mark `HYPERCLOUD_PASSWORD` as a masked/secret variable.

**Possible but discouraged — provider arguments:**

```hcl
provider "hypercloud" {
  endpoint = "https://hypercloud.example.com"
  username = "terraform-svc"
  password = var.hypercloud_password # never a literal string
}
```

The `password` argument is marked sensitive so Terraform hides it in plan
output, and provider configuration is not stored in state — but any literal
password in a `.tf` file ends up in version control. Do not hardcode
passwords in `.tf` files under any circumstances. If you must pass the
password through Terraform, use a sensitive variable fed from the environment
(`TF_VAR_hypercloud_password`).

## Service accounts and permissions

Use a dedicated HyperCloud account for Terraform with only the permissions it
needs (typically: list templates/networks/datastores, manage VMs, networks,
security groups, and images it owns). Data sources return only what the
account is allowed to see, so an under-privileged account manifests as
"missing" objects — see [troubleshooting](troubleshooting.md#permission-denied).

## TLS

- Certificate verification is **on by default** and the client negotiates TLS
  1.2 or newer.
- The client never follows HTTP redirects, so a misconfigured endpoint cannot
  silently forward your credentials elsewhere.
- If your cluster's certificate is signed by a private CA, add the CA to your
  operating system trust store. This is the correct fix for
  `x509: certificate signed by unknown authority`.
- `insecure_skip_verify = true` (or `HYPERCLOUD_INSECURE_SKIP_VERIFY=true`)
  disables verification entirely. That allows anyone on the network path to
  impersonate the API and capture your credentials. It exists **only** for
  isolated lab environments with self-signed certificates and no path to a
  proper CA. Never use it against a production cluster, and never commit
  configuration that sets it.

## Token expiry during long operations

Long applies (VM creation, image downloads) can outlive a token. The provider
handles this automatically via proactive refresh plus the single 401
re-auth-and-retry; you should never need to restart an apply because of token
expiry. If you see persistent 401 errors, the credentials themselves are wrong
or the account is disabled — see [troubleshooting](troubleshooting.md).
