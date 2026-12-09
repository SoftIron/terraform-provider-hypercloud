variable "template_name" {
  description = "Exact template name every fleet member instantiates from."
  type        = string
}

variable "name_prefix" {
  type    = string
  default = "tf-fleet"
}

variable "fleet" {
  description = "Fleet members keyed by a stable name. Keys become part of the VM name and must stay stable for the VM's lifetime."
  type = map(object({
    vcpu      = number
    memory_mb = number
  }))
  default = {
    web-1 = { vcpu = 2, memory_mb = 2048 }
    web-2 = { vcpu = 2, memory_mb = 2048 }
    cache = { vcpu = 1, memory_mb = 4096 }
  }
}
