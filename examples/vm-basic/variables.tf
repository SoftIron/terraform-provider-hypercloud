variable "template_name" {
  description = "Exact name of the VM template to instantiate (see examples/discovery)."
  type        = string
}

variable "vm_name" {
  description = "Name for the new VM."
  type        = string
  default     = "tf-vm-basic"
}

variable "vcpu" {
  description = "Number of virtual CPUs."
  type        = number
  default     = 1
}

variable "memory_mb" {
  description = "Memory in MB."
  type        = number
  default     = 1024
}
