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

# --- Platform ---------------------------------------------------------------

data "hypercloud_system_version" "this" {}

# --- Everything you need before deploying a VM -------------------------------

data "hypercloud_templates" "all" {}

data "hypercloud_images" "all" {}

data "hypercloud_networks" "all" {}

data "hypercloud_security_groups" "all" {}

data "hypercloud_datastores" "all" {}

data "hypercloud_hosts" "all" {}

# Cluster membership (cluster 0 is the default cluster on most installations;
# adjust via the variable if yours differs).
variable "cluster_id" {
  description = "Cluster ID to inspect."
  type        = number
  default     = 0
}

data "hypercloud_cluster" "main" {
  id = var.cluster_id
}
