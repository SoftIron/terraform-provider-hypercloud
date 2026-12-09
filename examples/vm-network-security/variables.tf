variable "template_name" {
  description = "Exact name of the VM template to instantiate."
  type        = string
}

variable "name_prefix" {
  description = "Prefix for the network, security group, and VM names."
  type        = string
  default     = "tf-app"
}

variable "cluster_id" {
  description = "Cluster to create the network in."
  type        = number
  default     = 0
}

variable "bridge" {
  description = "Host bridge backing the virtual network (site-specific; ask your administrator)."
  type        = string
  default     = "br0"
}

variable "network_start_ip" {
  description = "First IPv4 address of the network's address range."
  type        = string
  default     = "10.20.0.10"
}

variable "network_size" {
  description = "Number of addresses in the range."
  type        = number
  default     = 50
}

variable "vcpu" {
  description = "Virtual CPUs for the VM."
  type        = number
  default     = 2
}

variable "memory_mb" {
  description = "Memory in MB for the VM."
  type        = number
  default     = 2048
}
