# Getting Started

This guide takes you from nothing to a running VM managed by Terraform. It
assumes you know Terraform basics but nothing about HyperCloud.

## 1. What you need

- A HyperCloud cluster and the URL of its Manifold API endpoint, e.g.
  `https://hypercloud.example.com`. If you can log in to the HyperCloud
  dashboard, the same host usually serves the API.
- A HyperCloud username and password with permission to list templates and
  create VMs. Ask your platform administrator for a dedicated service account
  rather than using a personal one.
- Terraform >= 1.0 (or OpenTofu).

## 2. Configure credentials

Put the connection details in environment variables so they never enter your
configuration files or Terraform state:

```bash
export HYPERCLOUD_ENDPOINT="https://hypercloud.example.com"
export HYPERCLOUD_USERNAME="terraform-svc"
export HYPERCLOUD_PASSWORD="..."   # ideally injected by your secret manager
```

If your cluster uses a certificate signed by a private CA, prefer adding that
CA to your system trust store. Only for an isolated lab with self-signed
certificates, you may set `HYPERCLOUD_INSECURE_SKIP_VERIFY=true` — see
[authentication](authentication.md) for why this is dangerous anywhere else.

## 3. Verify connectivity (creates nothing)

Create `main.tf`:

```hcl
terraform {
  required_providers {
    hypercloud = {
      source  = "softiron/hypercloud"
      version = "~> 0.1"
    }
  }
}

provider "hypercloud" {}

data "hypercloud_system_version" "this" {}

output "hypercloud_version" {
  value = data.hypercloud_system_version.this.version
}
```

```bash
terraform init
terraform apply
```

If you see a version number, authentication and the read path work. Errors at
this step are almost always endpoint, credential, or TLS problems — see
[troubleshooting](troubleshooting.md).

## 4. Discover what exists

VMs are created **from templates** that your administrator has prepared, and
they attach to **existing networks**. Find yours:

```hcl
data "hypercloud_templates" "all" {}
data "hypercloud_networks" "all" {}

output "templates" {
  value = [for t in data.hypercloud_templates.all.templates : { id = t.id, name = t.name }]
}

output "networks" {
  value = [for n in data.hypercloud_networks.all.networks : { id = n.id, name = n.name }]
}
```

Run `terraform apply` again and note the template you want to base your VM on.
The [discovery example](../examples/discovery/) does this for every object
type, including datastores and cluster layout.

## 5. Create a VM

```hcl
data "hypercloud_templates" "base" {
  name = "ubuntu-22.04" # use one of the names from step 4
}

resource "hypercloud_vm" "first" {
  name        = "tf-first-vm"
  template_id = one(data.hypercloud_templates.base.templates).id

  vcpu      = 1
  memory_mb = 1024
}

output "first_vm" {
  value = {
    id    = hypercloud_vm.first.id
    state = hypercloud_vm.first.state_name
    ips   = hypercloud_vm.first.ip_addresses
  }
}
```

```bash
terraform plan    # review: one VM to create
terraform apply   # creates the VM and waits until it is running
terraform output  # shows ID, state, and IP addresses
```

The provider polls until the hypervisor reports the VM running (LCM state
RUNNING) before returning (default timeout 15 minutes, configurable via a
`timeouts` block). The guest OS may still be booting; wait for SSH or your
service separately before using the VM.

## 6. Clean up

```bash
terraform destroy
```

This terminates the VM and waits until HyperCloud confirms it is gone.

## Where to go next

- [Infrastructure concepts](infrastructure-concepts.md) — what templates,
  images, networks, and security groups are, and what Terraform owns.
- [examples/vm-basic/](../examples/vm-basic/) — this guide as a ready-made,
  variable-driven configuration.
- [examples/infrastructure-stack/](../examples/infrastructure-stack/) — a full
  managed stack: network + security group + VM.
- [Resource lifecycle](resource-lifecycle.md) — what updates in place and what
  forces replacement (important before you edit a live VM's sizing).
