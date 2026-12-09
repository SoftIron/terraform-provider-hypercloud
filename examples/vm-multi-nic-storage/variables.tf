variable "template_name" {
  description = "Exact name of the VM template to instantiate."
  type        = string
}

variable "public_network_name" {
  description = "Exact name of the existing public network."
  type        = string
}

variable "replication_network_name" {
  description = "Exact name of the existing replication network."
  type        = string
}

variable "name_prefix" {
  description = "Prefix for the security group and VM names."
  type        = string
  default     = "tf-storage"
}

variable "node_count" {
  description = "Number of storage nodes to create."
  type        = number
  default     = 3
}

variable "vcpu" {
  description = "Virtual CPUs per node."
  type        = number
  default     = 4
}

variable "memory_mb" {
  description = "Memory in MB per node."
  type        = number
  default     = 8192
}

variable "virtio_queues" {
  description = "Number of virtio queues per NIC, or \"auto\". Only meaningful with a virtio model."
  type        = string
  default     = "auto"
}

variable "boot_disk_mb" {
  description = "Size of the boot disk in MB."
  type        = number
  default     = 40960
}

variable "data_disk_count" {
  description = "Number of data disks to attach to each node."
  type        = number
  default     = 4
}

variable "data_disk_image_id" {
  description = "ID of the image backing each data disk."
  type        = number
}

variable "group_name" {
  description = "Name of the owning group, resolved to its numeric ID by the hypercloud_group data source. Leave null to accept the API account's default group."
  type        = string
  default     = null
}

variable "permissions" {
  description = "Access bits as three octal digits (owner, group, other), each the sum of USE=4, MANAGE=2, ADMIN=1. Leave null to accept the cluster default."
  type        = string
  default     = null
}

variable "ssh_public_key" {
  description = "SSH public key injected via the VM context. Never put a private key here."
  type        = string
}
