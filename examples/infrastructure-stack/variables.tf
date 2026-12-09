variable "template_name" {
  description = "Exact name of the VM template both tiers instantiate from."
  type        = string
}

variable "name_prefix" {
  description = "Prefix for every object the stack creates."
  type        = string
  default     = "tf-stack"
}

variable "cluster_id" {
  description = "Cluster to create the network in."
  type        = number
  default     = 0
}

variable "bridge" {
  description = "Host bridge backing the stack network (site-specific)."
  type        = string
  default     = "br0"
}

variable "network_start_ip" {
  description = "First IPv4 address of the stack network's range."
  type        = string
  default     = "10.30.0.10"
}

variable "network_size" {
  description = "Number of addresses in the range."
  type        = number
  default     = 100
}

variable "app_port" {
  description = "TCP port the app tier accepts from within the stack network."
  type        = number
  default     = 8080
}

variable "ssh_public_key" {
  description = "SSH public key injected into both VMs via contextualization. Public keys only — never a private key or password."
  type        = string
}

variable "web_vcpu" {
  type    = number
  default = 2
}

variable "web_memory_mb" {
  type    = number
  default = 2048
}

variable "app_vcpu" {
  type    = number
  default = 2
}

variable "app_memory_mb" {
  type    = number
  default = 4096
}
