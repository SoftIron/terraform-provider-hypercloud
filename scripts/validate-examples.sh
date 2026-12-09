#!/usr/bin/env bash
# validate-examples.sh — terraform fmt + terraform validate for every example.
#
# Uses a dev_overrides CLI config pointing at the locally built provider
# binary, so no registry access or `terraform init` is required. Run
# `make build` (or `make validate-examples`, which does) first.

set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

if ! command -v terraform >/dev/null 2>&1; then
    echo "terraform not found on PATH; cannot validate examples" >&2
    exit 1
fi
if [[ ! -x "$repo_root/terraform-provider-hypercloud" ]]; then
    echo "provider binary not found; run 'make build' first" >&2
    exit 1
fi

echo "==> terraform fmt -check -recursive examples"
terraform fmt -check -recursive "$repo_root/examples"

tmpdir="$(mktemp -d)"
trap 'rm -rf "$tmpdir"' EXIT
cat > "$tmpdir/dev.tfrc" <<EOF
provider_installation {
  dev_overrides {
    "softiron/hypercloud" = "$repo_root"
  }
  direct {}
}
EOF
export TF_CLI_CONFIG_FILE="$tmpdir/dev.tfrc"
export TF_IN_AUTOMATION=1

fail=0
# Validate every example directory that contains .tf files, except the
# tfplugindocs snippet directories (examples/resources/*, examples/data-sources/*),
# which are documentation fragments rather than standalone configurations.
while IFS= read -r dir; do
    case "$dir" in
        */examples/resources/*|*/examples/data-sources/*) continue ;;
    esac
    echo "==> terraform validate: ${dir#"$repo_root"/}"
    # `terraform get` installs local modules without provider installation
    # (dev_overrides supplies the provider); it is a no-op elsewhere.
    if ! (cd "$dir" && terraform get > "$tmpdir/out.txt" 2>&1 && terraform validate -no-color > "$tmpdir/out.txt" 2>&1); then
        echo "VALIDATE FAILED: ${dir#"$repo_root"/}"
        cat "$tmpdir/out.txt"
        fail=1
    fi
done < <(find "$repo_root/examples" -name '*.tf' -exec dirname {} \; | sort -u)

# Remove module-installation artifacts left by `terraform get`.
find "$repo_root/examples" -type d -name '.terraform' -prune -exec rm -rf {} + 2>/dev/null || true

if [[ $fail -ne 0 ]]; then
    echo "example validation failed" >&2
    exit 1
fi
echo "All examples validated."
