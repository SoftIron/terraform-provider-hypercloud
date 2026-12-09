# Import an existing VM by its numeric instance ID.
# The provider recovers template_id and the boolean defaults from the VM, so a
# minimal matching configuration plans clean. Sizing inputs (vcpu, memory_mb,
# context, ...) are write-only overrides the API does not echo back: leave
# them unset for imported VMs, and always run `terraform plan` before apply.
terraform import hypercloud_vm.web 4242
