terraform {
  required_providers {
    hypercloud = {
      source  = "softiron/hypercloud"
      version = "~> 0.1"
    }
  }
}

# Credentials come from HYPERCLOUD_* environment variables.
provider "hypercloud" {}

# Two differently-sized VMs from the same small module. The module hides the
# template lookup, contextualization, and timeout details behind a clean
# interface.
module "web" {
  source = "./modules/hypercloud-vm"

  name           = "${var.name_prefix}-web"
  template_name  = var.template_name
  vcpu           = 2
  memory_mb      = 2048
  ssh_public_key = var.ssh_public_key
}

module "worker" {
  source = "./modules/hypercloud-vm"

  name           = "${var.name_prefix}-worker"
  template_name  = var.template_name
  vcpu           = 4
  memory_mb      = 8192
  ssh_public_key = var.ssh_public_key

  extra_context = {
    ROLE = "worker"
  }
}
