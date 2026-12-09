# Provider Configuration

Every argument is optional in the `provider` block because each can come from
an environment variable. Explicit configuration wins over the environment.

| Argument | Env var | Default | Purpose |
| --- | --- | --- | --- |
| `endpoint` | `HYPERCLOUD_ENDPOINT` | — (required) | Base URL or host of the Manifold API |
| `username` | `HYPERCLOUD_USERNAME` | — (required) | API username |
| `password` | `HYPERCLOUD_PASSWORD` | — (required) | API password (sensitive) |
| `insecure_skip_verify` | `HYPERCLOUD_INSECURE_SKIP_VERIFY` | `false` | Disable TLS verification (lab only) |
| `timeout` | `HYPERCLOUD_TIMEOUT` | `30s` | Per-request HTTP timeout |

## endpoint

A URL or bare host: `https://hypercloud.example.com`,
`hypercloud.example.com` (https is assumed), or `https://host:8443`. Only
`http` and `https` schemes are accepted; anything else fails at configure
time with a clear error. A path prefix is preserved if your API is behind one.
Do not include the `/manifold-api` path — the provider appends it.

Credentials embedded in the URL (`https://user:pass@host`) are **rejected**. The
endpoint is written to debug logs and appears in error messages, so a password
placed there would leak into both. Use `username` and `password`, or the
`HYPERCLOUD_*` environment variables.

## username / password

See [authentication](authentication.md). `password` is marked sensitive; both
are required (via argument or environment). Missing values fail at configure
time, before any resource is touched.

## insecure_skip_verify

Boolean, defaults to `false` (verification on). When enabled the provider
logs a warning. Appropriate **only** for controlled lab environments with
self-signed certificates — see the [TLS section](authentication.md#tls) for
the risks and the proper CA-based alternative.

## timeout

A Go duration string (`"30s"`, `"2m"`) — a bare number such as `"30"` is
rejected, as is zero or a negative duration. This bounds each individual HTTP
request, **not** long-running operations: VM creation, image readiness, and
deletion waits are governed by per-resource `timeouts` blocks instead:

```hcl
resource "hypercloud_vm" "app" {
  # ...
  timeouts {
    create = "30m"
    update = "15m"
    delete = "10m"
  }
}
```

Defaults: VM create/update/delete 15m; image create 20m; network, security
group, and image delete 5m.

## Multiple clusters

Use provider aliases:

```hcl
provider "hypercloud" {
  alias    = "site_a"
  endpoint = var.site_a_endpoint
}

provider "hypercloud" {
  alias    = "site_b"
  endpoint = var.site_b_endpoint
}

resource "hypercloud_vm" "a" {
  provider = hypercloud.site_a
  # ...
}
```

Note that the `HYPERCLOUD_USERNAME`/`HYPERCLOUD_PASSWORD` environment applies
to every alias that does not set its own `username`/`password`; use
per-alias sensitive variables if the clusters have different credentials.
