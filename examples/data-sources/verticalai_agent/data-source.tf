data "verticalai_agent" "front_desk" {
  id      = "harbour-dental/front-desk"
  version = "published"
}

output "live_greeting" {
  value = jsondecode(data.verticalai_agent.front_desk.spec).greeting
}
