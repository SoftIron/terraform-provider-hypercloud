# Download an OS image into a datastore.
resource "hypercloud_image" "ubuntu" {
  name         = "ubuntu-22.04"
  datastore_id = 1
  type         = "OS"

  template = <<-EOT
    PATH   = "https://cloud-images.ubuntu.com/jammy/current/jammy-server-cloudimg-amd64.img"
    FORMAT = "qcow2"
  EOT
}

# An empty datablock image of a fixed size.
resource "hypercloud_image" "data" {
  name         = "scratch-10g"
  datastore_id = 1
  type         = "DATABLOCK"

  template = <<-EOT
    SIZE       = "10240"
    FORMAT     = "qcow2"
    PERSISTENT = "YES"
  EOT
}
