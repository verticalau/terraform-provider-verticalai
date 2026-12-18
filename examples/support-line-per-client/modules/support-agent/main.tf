terraform {
  required_providers {
    verticalai = {
      source  = "verticalau/verticalai"
      version = "~> 0.1"
    }
  }
}

variable "workspace" {
  type = string
}

variable "client_name" {
  type = string
}

variable "app_name" {
  type = string
}

variable "escalation_number" {
  type        = string
  description = "Who the agent puts urgent calls through to, in E.164."
}

variable "status_page_url" {
  type = string
}

variable "runbook" {
  type        = string
  description = "What the client's app does and how to triage it, in plain text."
}

variable "ticket_api_key" {
  type      = string
  sensitive = true
  ephemeral = true
}

variable "ticket_api_key_version" {
  type = string
}

resource "verticalai_agent" "support" {
  workspace = var.workspace
  name      = "${var.client_name} support line"
  channels  = ["voice"]
  timezone  = "Australia/Perth"
  greeting  = "${var.client_name} support, what's happening with ${var.app_name}?"
  system_prompt = templatefile("${path.module}/prompt.md.tftpl", {
    client_name = var.client_name
    app_name    = var.app_name
  })

  builtin_tools = jsonencode([
    { name = "end_call" },
    {
      name   = "transfer_to_human"
      config = jsonencode({ destination = var.escalation_number, screening = "press1" })
    },
  ])

  http_tools = jsonencode([
    {
      name        = "open_ticket"
      description = "Opens a support ticket once you know what's wrong, how bad it is and how to reach the caller."
      method      = "POST"
      url         = "https://support.example.com/api/tickets"
      headers     = { Authorization = "Bearer {{ticket_api_key}}" }
      params = {
        type = "object"
        properties = {
          summary         = { type = "string", description = "What's wrong, in one or two sentences." }
          severity        = { type = "string", enum = ["urgent", "normal"] }
          callback_number = { type = "string", description = "The best number to ring the caller back on." }
        }
        required = ["summary", "severity", "callback_number"]
      }
    },
  ])

  variables = {
    app_name        = var.app_name
    status_page_url = var.status_page_url
  }

  knowledge = [
    { name = "Runbook", text = var.runbook },
    { name = "Status page", url = var.status_page_url },
  ]
}

resource "verticalai_agent_secret" "ticket_api_key" {
  agent            = verticalai_agent.support.id
  name             = "ticket_api_key"
  value_wo         = var.ticket_api_key
  value_wo_version = var.ticket_api_key_version
}

resource "verticalai_test_scenario" "outage" {
  agent            = verticalai_agent.support.id
  name             = "Reports an outage"
  instructions     = "You run operations at ${var.client_name}. ${var.app_name} has been down for ten minutes and customers can't log in."
  expected_outcome = "The agent asks how widespread it is, opens a ticket marked urgent and puts the caller through."
  assertions       = jsonencode([{ type = "tool_called", tool = "open_ticket" }])
}

resource "verticalai_agent_publish" "support" {
  agent = verticalai_agent.support.id
  triggers = {
    agent  = verticalai_agent.support.revision
    secret = verticalai_agent_secret.ticket_api_key.value_wo_version
    tests  = verticalai_test_scenario.outage.id
  }
}

output "agent" {
  value = verticalai_agent_publish.support.agent
}
