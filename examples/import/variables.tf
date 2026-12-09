variable "vm_name" {
  description = "The CURRENT name of the VM being imported (must match, or the first plan renames it)."
  type        = string
}

variable "template_id" {
  description = "The template the VM was instantiated from (shown by 'terraform plan' after import if unsure)."
  type        = number
}
