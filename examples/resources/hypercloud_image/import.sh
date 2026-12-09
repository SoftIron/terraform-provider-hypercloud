# Import an existing image by its numeric ID. The free-form `template` body is
# write-only; reconcile it after import using the observed `template_json`.
terraform import hypercloud_image.ubuntu 42
