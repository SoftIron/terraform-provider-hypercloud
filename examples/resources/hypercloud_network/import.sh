# Import an existing virtual network by its numeric ID.
# The free-form `template` body is write-only and not echoed back; reconcile it
# after import using the observed `template_json` attribute as a reference.
terraform import hypercloud_network.private 7
