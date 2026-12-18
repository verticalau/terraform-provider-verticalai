package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func agentConfig(url, greeting string) string {
	return providerBlock(url) + fmt.Sprintf(`
resource "verticalai_agent" "support" {
  workspace     = "lab"
  name          = "Harbour Dental support"
  system_prompt = "You answer the phone for Harbour Dental."
  greeting      = %q
  channels      = ["voice"]
  timezone      = "Australia/Sydney"
  deletion_mode = "delete"

  settings = jsonencode({ callRecordingEnabled = false })

  builtin_tools = jsonencode([
    { name = "end_call" },
  ])

  http_tools = jsonencode([
    { name = "find_booking", description = "Finds a booking by mobile number.", method = "GET", url = "https://example.com/bookings?mobile={{mobile}}" },
  ])

  variables = {
    clinic_name = "Harbour Dental"
  }

  knowledge = [
    { name = "Hours", text = "Open 8 am to 5 pm on weekdays." },
  ]

  spec = jsonencode({
    callHandling = { maxCallDurationSecs = 600 }
  })
}

resource "verticalai_agent_secret" "booking_key" {
  agent            = verticalai_agent.support.id
  name             = "booking_api_key"
  value_wo         = "s3cret"
  value_wo_version = "1"
}

resource "verticalai_test_scenario" "booking" {
  agent            = verticalai_agent.support.id
  name             = "Moves a booking"
  instructions     = "You want to move Thursday's check-up to Friday."
  expected_outcome = "The agent finds the booking and offers Friday times."
  tags             = ["bookings"]
  rubrics          = ["Did the agent confirm the new time back to the caller?"]
  assertions       = jsonencode([{ type = "tool_called", tool = "find_booking" }])
}

resource "verticalai_agent_publish" "live" {
  agent          = verticalai_agent.support.id
  allow_untested = true
  triggers = {
    agent  = verticalai_agent.support.revision
    secret = verticalai_agent_secret.booking_key.value_wo_version
    test   = verticalai_test_scenario.booking.id
  }
}
`, greeting)
}

func TestAgentLifecycle(t *testing.T) {
	f, srv := newFakeAPI(t)
	var firstRevision string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		CheckDestroy: func(*terraform.State) error {
			if len(f.agents) != 0 {
				return fmt.Errorf("%d agents left after destroy", len(f.agents))
			}
			if len(f.scenarios) != 0 {
				return fmt.Errorf("%d tests left after destroy", len(f.scenarios))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: agentConfig(srv.URL, "Harbour Dental, how can I help?"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("verticalai_agent.support", "id", "lab/harbour-dental-support"),
					resource.TestCheckResourceAttr("verticalai_agent_publish.live", "version", "1"),
					resource.TestCheckNoResourceAttr("verticalai_agent_secret.booking_key", "value_wo"),
					resource.TestCheckResourceAttrWith("verticalai_agent.support", "revision", func(v string) error {
						firstRevision = v
						return nil
					}),
					func(*terraform.State) error {
						a := f.agents["lab/harbour-dental-support"]
						if !a.published || f.publishes != 1 {
							return fmt.Errorf("published=%v publishes=%d", a.published, f.publishes)
						}
						if got := a.spec["settings"].(map[string]any); got["callRecordingEnabled"] != false || got["aiDisclosureEnabled"] != true || got["timezone"] != "Australia/Sydney" {
							return fmt.Errorf("settings didn't merge: %v", got)
						}
						if n := len(listOf(a.spec["builtinTools"])); n != 1 {
							return fmt.Errorf("builtin tools not authoritative: %d", n)
						}
						if !a.secrets["booking_api_key"] {
							return fmt.Errorf("secret not set")
						}
						return nil
					},
				),
			},
			{
				Config: agentConfig(srv.URL, "Thanks for calling Harbour Dental."),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("verticalai_agent_publish.live", "version", "2"),
					resource.TestCheckResourceAttrWith("verticalai_agent.support", "revision", func(v string) error {
						if v == firstRevision {
							return fmt.Errorf("revision didn't change")
						}
						return nil
					}),
					func(*terraform.State) error {
						if f.publishes != 2 {
							return fmt.Errorf("publishes = %d, want 2", f.publishes)
						}
						vars := listOf(f.agents["lab/harbour-dental-support"].spec["variables"])
						if len(vars) != 2 {
							return fmt.Errorf("the secret should survive a variables update: %v", vars)
						}
						return nil
					},
				),
			},
			{
				PreConfig: func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					a := f.agents["lab/harbour-dental-support"]
					a.spec["greeting"] = "Edited in the app"
					a.spec["voice"] = map[string]any{"id": "another-voice"}
					a.version++
					a.published = false
				},
				Config: agentConfig(srv.URL, "Thanks for calling Harbour Dental."),
				Check: func(*terraform.State) error {
					a := f.agents["lab/harbour-dental-support"]
					if a.spec["greeting"] != "Thanks for calling Harbour Dental." || !a.published {
						return fmt.Errorf("drift not fixed: %v published=%v", a.spec["greeting"], a.published)
					}
					if a.spec["voice"].(map[string]any)["id"] != "another-voice" {
						return fmt.Errorf("an unmanaged field was overwritten")
					}
					return nil
				},
			},
			{
				ResourceName:      "verticalai_agent.support",
				ImportState:       true,
				ImportStateId:     "lab/harbour-dental-support",
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"settings", "builtin_tools", "http_tools", "spec", "model", "deletion_mode", "revision",
				},
			},
		},
	})
}

func TestAgentPlanIsStableWithoutOptionalFields(t *testing.T) {
	_, srv := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL) + `
resource "verticalai_agent" "min" {
  workspace = "lab"
  name      = "Corner Bakery orders"
}
`,
				Check: resource.TestCheckResourceAttr("verticalai_agent.min", "deletion_mode", "archive"),
			},
		},
	})
}

func TestPublishRefusesUntestedDraft(t *testing.T) {
	f, srv := newFakeAPI(t)
	f.refuse = "suite_not_green"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL) + `
resource "verticalai_agent" "a" {
  workspace     = "lab"
  name          = "Riverside Plumbing"
  system_prompt = "You answer the phone for Riverside Plumbing."
}

resource "verticalai_agent_publish" "live" {
  agent    = verticalai_agent.a.id
  triggers = { agent = verticalai_agent.a.revision }
}
`,
				ExpectError: regexp.MustCompile(`allow_untested`),
			},
		},
	})
}

func TestSpecRejectsTypedFields(t *testing.T) {
	_, srv := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL) + `
resource "verticalai_agent" "a" {
  workspace = "lab"
  name      = "Riverside Plumbing"
  spec      = jsonencode({ greeting = "Hello" })
}
`,
				ExpectError: regexp.MustCompile(`greeting`),
			},
		},
	})
}

func TestSecretRecreatedWhenRemovedInApp(t *testing.T) {
	f, srv := newFakeAPI(t)
	config := providerBlock(srv.URL) + `
resource "verticalai_agent" "a" {
  workspace = "lab"
  name      = "Riverside Plumbing"
}

resource "verticalai_agent_secret" "key" {
  agent = verticalai_agent.a.id
  name  = "crm_key"
  value = "abc"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					f.mu.Lock()
					delete(f.agents["lab/riverside-plumbing"].secrets, "crm_key")
					f.mu.Unlock()
				},
				Config: config,
				Check: func(*terraform.State) error {
					if !f.agents["lab/riverside-plumbing"].secrets["crm_key"] {
						return fmt.Errorf("secret not put back")
					}
					return nil
				},
			},
		},
	})
}

func TestPhoneNumberAssignment(t *testing.T) {
	f, srv := newFakeAPI(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviders(),
		CheckDestroy: func(*terraform.State) error {
			if f.numbers[0]["agentId"] != nil {
				return fmt.Errorf("number still assigned")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: providerBlock(srv.URL) + `
resource "verticalai_agent" "a" {
  workspace = "lab"
  name      = "Riverside Plumbing"
}

resource "verticalai_phone_number_assignment" "main" {
  workspace    = "lab"
  phone_number = "+61800000001"
  agent        = verticalai_agent.a.id
}

data "verticalai_workspace" "lab" {
  slug = "lab"
}

data "verticalai_agent" "a" {
  id = verticalai_agent.a.id
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("verticalai_phone_number_assignment.main", "id", "num-1"),
					resource.TestCheckResourceAttr("data.verticalai_workspace.lab", "id", "ws-lab"),
					resource.TestCheckResourceAttr("data.verticalai_agent.a", "name", "Riverside Plumbing"),
					resource.TestCheckResourceAttr("data.verticalai_agent.a", "published", "false"),
				),
			},
		},
	})
}
