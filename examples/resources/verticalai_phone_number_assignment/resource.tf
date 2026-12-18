resource "verticalai_phone_number_assignment" "main_line" {
  workspace    = "harbour-dental"
  phone_number = "+61290000001"
  agent        = verticalai_agent.front_desk.id

  # Assign the number once the agent is live.
  depends_on = [verticalai_agent_publish.front_desk]
}
