variable "template_name" {
  description = "Exact template name both VMs instantiate from."
  type        = string
}

variable "name_prefix" {
  type    = string
  default = "tf-mod"
}

variable "ssh_public_key" {
  description = "SSH public key injected into both VMs (public keys only)."
  type        = string
  default     = null
}
