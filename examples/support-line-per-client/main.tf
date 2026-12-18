terraform {
  required_providers {
    verticalai = {
      source  = "verticalau/verticalai"
      version = "~> 0.1"
    }
  }
}

provider "verticalai" {}

# One support-line agent per client app, all from the same template.
# Add a client here and the next apply builds, tests and publishes its agent.
variable "clients" {
  type = map(object({
    client_name       = string
    app_name          = string
    escalation_number = string
    status_page_url   = string
    runbook           = string
  }))
  default = {
    northwind = {
      client_name       = "Northwind Freight"
      app_name          = "the booking portal"
      escalation_number = "+61800000101"
      status_page_url   = "https://status.northwind.example.com"
      runbook           = "The booking portal takes freight bookings from customers. Logins go through the customer's own email."
    }
    bluegum = {
      client_name       = "Bluegum Health"
      app_name          = "the patient app"
      escalation_number = "+61800000102"
      status_page_url   = "https://status.bluegum.example.com"
      runbook           = "The patient app books appointments and shows test results. It runs nightly syncs at 2 am."
    }
  }
}

variable "ticket_api_keys" {
  type      = map(string)
  sensitive = true
  ephemeral = true
}

module "support_agent" {
  source   = "./modules/support-agent"
  for_each = var.clients

  workspace              = "managed-support"
  client_name            = each.value.client_name
  app_name               = each.value.app_name
  escalation_number      = each.value.escalation_number
  status_page_url        = each.value.status_page_url
  runbook                = each.value.runbook
  ticket_api_key         = var.ticket_api_keys[each.key]
  ticket_api_key_version = "1"
}

output "agents" {
  value = { for k, m in module.support_agent : k => m.agent }
}
