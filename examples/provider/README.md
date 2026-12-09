# Minimal provider configuration

The smallest safe provider setup: endpoint and credentials come from
environment variables, TLS verification stays on (the default), and no secret
ever appears in a `.tf` file or in Terraform state.

## Prerequisites

- A HyperCloud Manifold API endpoint and credentials.

## Usage

```bash
export HYPERCLOUD_ENDPOINT="https://hypercloud.example.com"
export HYPERCLOUD_USERNAME="terraform-svc"
export HYPERCLOUD_PASSWORD="..."     # from your secret manager

terraform init
terraform plan   # nothing to create — this scenario only configures the provider
```

This directory is also the provider-configuration snippet embedded in the
generated documentation. Combine it with any other scenario.

## Notes

- Certificate verification is on by default. For an isolated lab with
  self-signed certificates only, `export HYPERCLOUD_INSECURE_SKIP_VERIFY=true`
  — see [docs/authentication.md](../../docs/authentication.md) before doing so.
- The optional `timeout` argument bounds individual HTTP requests. Long
  operations (VM creation, image downloads) are controlled by per-resource
  `timeouts` blocks instead.
