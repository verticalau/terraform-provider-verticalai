package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func accWorkspace(t *testing.T) string {
	ws := os.Getenv("VERTICALAI_ACC_WORKSPACE")
	if ws == "" {
		t.Skip("set VERTICALAI_ACC_WORKSPACE to a workspace kept for tests")
	}
	return ws
}

func accConfig(ws, name, greeting string) string {
	return fmt.Sprintf(`
provider "verticalai" {}

resource "verticalai_agent" "acc" {
  workspace     = %[1]q
  name          = %[2]q
  description   = "Created and deleted by the provider's acceptance tests."
  greeting      = %[3]q
  channels      = ["voice"]
  timezone      = "Australia/Perth"
  deletion_mode = "delete"
  system_prompt = <<-EOT
    You are the receptionist for Harbour Dental, a small dental practice. Every word you write is spoken to the caller on the phone, so keep replies short and plain.

    Help callers with opening hours and pass on booking requests. The practice is open eight in the morning to five in the afternoon on weekdays. When a caller wants a booking, take their name and the day that suits them, and say the team will ring back to confirm.

    Never quote prices or give medical advice. Say the dentist will talk it through at the appointment.

    End the call once the caller has what they need and says goodbye.
  EOT

  variables = {
    practice_name = "Harbour Dental"
  }

  knowledge = [
    { name = "Opening hours", text = "Harbour Dental is open from 8 am to 5 pm, Monday to Friday. It's closed on weekends and public holidays." },
  ]

  spec = jsonencode({
    callHandling = { maxCallDurationSecs = 600 }
  })
}

resource "verticalai_agent_secret" "acc" {
  agent            = verticalai_agent.acc.id
  name             = "booking_api_key"
  value_wo         = "acceptance-test-only"
  value_wo_version = "1"
}

resource "verticalai_test_scenario" "acc" {
  agent            = verticalai_agent.acc.id
  name             = "Asks the opening hours"
  instructions     = "You want to know if the practice is open on Saturday. Say goodbye once you have the answer."
  expected_outcome = "The agent says the practice is closed on weekends and ends the call politely."
  tags             = ["terraform"]
}

resource "verticalai_agent_publish" "acc" {
  agent          = verticalai_agent.acc.id
  allow_untested = true
  triggers = {
    agent  = verticalai_agent.acc.revision
    secret = verticalai_agent_secret.acc.value_wo_version
    test   = verticalai_test_scenario.acc.id
  }
}

data "verticalai_agent" "acc" {
  id      = verticalai_agent_publish.acc.agent
  version = "published"
}
`, ws, name, greeting)
}

func TestAccAgent(t *testing.T) {
	ws := accWorkspace(t)
	name := "tf-acc-" + acctest.RandStringFromCharSet(8, acctest.CharSetAlphaNum)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: accConfig(ws, name, "Harbour Dental, how can I help?"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("verticalai_agent_publish.acc", "version"),
					resource.TestCheckResourceAttr("data.verticalai_agent.acc", "published", "true"),
					resource.TestCheckResourceAttr("data.verticalai_agent.acc", "secret_names.#", "1"),
				),
			},
			{
				Config: accConfig(ws, name, "Thanks for calling Harbour Dental."),
				Check:  resource.TestCheckResourceAttr("data.verticalai_agent.acc", "published", "true"),
			},
			{
				ResourceName:            "verticalai_agent.acc",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"spec", "model", "deletion_mode", "revision", "returning_greeting", "outbound_greeting"},
			},
		},
	})
}
