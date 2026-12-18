resource "verticalai_test_scenario" "moves_a_booking" {
  agent            = verticalai_agent.front_desk.id
  name             = "Moves a booking"
  instructions     = "You're booked in for a check-up on Thursday and want to move it to Friday morning."
  expected_outcome = "The agent finds the booking and offers Friday morning times."
  rubrics          = ["Did the agent read the new time back to the caller?"]
  assertions       = jsonencode([{ type = "tool_called", tool = "find_booking" }])
}
