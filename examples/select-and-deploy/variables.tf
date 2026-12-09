variable "template_name_regex" {
  description = "RE2 regex selecting exactly one template (e.g. \"^ubuntu-22\\\\.04\")."
  type        = string
}

variable "network_name" {
  description = "Exact name of the existing network to attach to."
  type        = string
}

variable "security_group_name" {
  description = "Exact name of the existing security group for the NIC."
  type        = string
}

variable "vm_name" {
  type    = string
  default = "tf-selected-vm"
}

variable "vcpu" {
  type    = number
  default = 2
}

variable "memory_mb" {
  type    = number
  default = 2048
}
