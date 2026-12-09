terraform {
  required_providers {
    hypercloud = {
      source  = "softiron/hypercloud"
      version = "~> 0.1"
    }
  }
}

# Recommended: supply the endpoint and credentials via environment variables
# so secrets never appear in configuration files or in Terraform state:
#
#   export HYPERCLOUD_ENDPOINT="https://hypercloud.example.com"
#   export HYPERCLOUD_USERNAME="terraform-svc"
#   export HYPERCLOUD_PASSWORD="..."   # e.g. from your secret manager
#
provider "hypercloud" {
  # endpoint may also be set here instead of via HYPERCLOUD_ENDPOINT:
  # endpoint = var.hypercloud_endpoint

  # TLS certificate verification is ON by default. Never disable it outside
  # an isolated lab; see the authentication guide.

  # Optional per-request HTTP timeout (default "30s"):
  # timeout = "60s"
}
