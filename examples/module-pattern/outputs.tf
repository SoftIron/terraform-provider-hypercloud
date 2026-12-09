output "web" {
  value = {
    id  = module.web.id
    ips = module.web.ip_addresses
  }
}

output "worker" {
  value = {
    id  = module.worker.id
    ips = module.worker.ip_addresses
  }
}
