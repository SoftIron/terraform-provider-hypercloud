variable "name" {
  description = "VM name (also used as the contextualized hostname)."
  type        = string
}

variable "template_name" {
  description = "Exact template name to instantiate from."
  type        = string
}

variable "vcpu" {
  type    = number
  default = 1
}

variable "memory_mb" {
  type    = number
  default = 1024
}

variable "network_id" {
  description = "Virtual network to attach; null uses the template's default networking."
  type        = number
  default     = null
}

variable "security_group_ids" {
  description = "Security groups for the NIC (only used when network_id is set)."
  type        = list(number)
  default     = []
}

variable "ssh_public_key" {
  description = "SSH public key to inject via contextualization (public keys only)."
  type        = string
  default     = null
}

variable "extra_context" {
  description = "Additional CONTEXT key/values. Never put secrets here — context is stored in Terraform state."
  type        = map(string)
  default     = {}
}

variable "create_timeout" {
  type    = string
  default = "20m"
}
