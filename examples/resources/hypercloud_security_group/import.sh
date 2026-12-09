# Import an existing security group by its numeric ID. The free-form `template`
# (rules) body is write-only; reconcile it after import using `template_json`.
terraform import hypercloud_security_group.web 3
