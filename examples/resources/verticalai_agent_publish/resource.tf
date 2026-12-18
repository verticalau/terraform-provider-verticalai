resource "verticalai_agent_publish" "front_desk" {
  agent = verticalai_agent.front_desk.id

  # Publish again whenever the agent, its secret or its tests change.
  triggers = {
    agent  = verticalai_agent.front_desk.revision
    secret = verticalai_agent_secret.booking_api_key.value_wo_version
    tests  = join(",", [verticalai_test_scenario.moves_a_booking.id])
  }
}
