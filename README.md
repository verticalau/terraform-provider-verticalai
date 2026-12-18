# Terraform provider for Vertical AI

Build, test and publish [Vertical AI](https://verticalai.com.au) voice and text agents as code, with Terraform or OpenTofu.

```hcl
terraform {
  required_providers {
    verticalai = {
      source  = "verticalau/verticalai"
      version = "~> 0.1"
    }
  }
}

provider "verticalai" {}

resource "verticalai_agent" "front_desk" {
  workspace     = "harbour-dental"
  name          = "Front desk"
  channels      = ["voice"]
  timezone      = "Australia/Sydney"
  greeting      = "Harbour Dental, how can I help?"
  system_prompt = file("prompts/front-desk.md")
}

resource "verticalai_agent_publish" "front_desk" {
  agent    = verticalai_agent.front_desk.id
  triggers = { agent = verticalai_agent.front_desk.revision }
}
```

Set `VERTICALAI_TOKEN` to a personal access token from **Settings > API tokens**, then run `terraform apply`.

## What it manages

| Resource | What it does |
|---|---|
| `verticalai_agent` | The agent: prompt, greetings, channels, voice, model, tools, variables, knowledge and any other spec field |
| `verticalai_agent_secret` | A secret variable, such as an API key a tool sends. Write-only on Terraform 1.11 and later |
| `verticalai_test_scenario` | A test the platform plays against the agent |
| `verticalai_agent_publish` | Publishes the draft, so callers get it |
| `verticalai_phone_number_assignment` | Points one of the workspace's numbers at an agent |

Data sources: `verticalai_workspace` and `verticalai_agent`.

Changes land on the agent's draft and go live only when `verticalai_agent_publish` runs. Terraform manages only the fields you set, so a setting changed in the app that your configuration doesn't mention is left alone.

## One agent per client

[`examples/support-line-per-client`](examples/support-line-per-client) stamps a support-line agent for each client app from one module, with `for_each` over a map of clients. Add a client to the map, and the next apply builds its agent, sets its key, adds its test and publishes it.

## Docs

- Provider reference: [registry.terraform.io/providers/verticalau/verticalai](https://registry.terraform.io/providers/verticalau/verticalai/latest/docs)
- Guide: [docs.verticalai.com.au/docs/platform/terraform](https://docs.verticalai.com.au/docs/platform/terraform)

## Develop

```sh
go test ./...
go generate ./...
```

Acceptance tests create and delete real agents. They run in CI against a workspace kept for tests, signed in with the workflow's OIDC token.

## Signing key

Releases are signed with the key in [`signing-key.asc`](signing-key.asc), fingerprint `1B12ED1FFB1A427F0CDE9F2DCCFE03B0AB6F3E26`.

## Licence

[MPL-2.0](LICENSE)
