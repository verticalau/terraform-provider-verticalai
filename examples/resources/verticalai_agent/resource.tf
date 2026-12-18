resource "verticalai_agent" "front_desk" {
  workspace = "harbour-dental"
  name      = "Front desk"
  channels  = ["voice"]
  timezone  = "Australia/Sydney"
  greeting  = "Harbour Dental, how can I help?"

  system_prompt = file("${path.module}/prompts/front-desk.md")

  settings = jsonencode({
    callRecordingEnabled = true
  })

  builtin_tools = jsonencode([
    { name = "end_call" },
    {
      name   = "transfer_to_human"
      config = jsonencode({ destination = "+61290000000", screening = "press1" })
    },
  ])

  http_tools = jsonencode([
    {
      name        = "find_booking"
      description = "Finds the caller's next booking by their mobile number."
      method      = "GET"
      url         = "https://bookings.example.com/api/bookings?mobile={{args.mobile}}"
      headers     = { Authorization = "Bearer {{booking_api_key}}" }
      params = {
        type       = "object"
        properties = { mobile = { type = "string", description = "The caller's mobile, digits only." } }
        required   = ["mobile"]
      }
    },
  ])

  variables = {
    practice_name = "Harbour Dental"
  }

  knowledge = [
    { name = "Opening hours", text = "Open 8 am to 5 pm, Monday to Friday." },
    { name = "Parking", url = "https://harbourdental.example.com/parking" },
  ]

  spec = jsonencode({
    callHandling = { maxCallDurationSecs = 900 }
  })
}
