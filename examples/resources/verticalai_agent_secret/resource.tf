variable "booking_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "verticalai_agent_secret" "booking_api_key" {
  agent            = verticalai_agent.front_desk.id
  name             = "booking_api_key"
  value_wo         = var.booking_api_key
  value_wo_version = "2026-12"
}
