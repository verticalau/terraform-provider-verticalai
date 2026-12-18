terraform {
  required_providers {
    verticalai = {
      source  = "verticalau/verticalai"
      version = "~> 0.1"
    }
  }
}

# Reads the token from VERTICALAI_TOKEN.
provider "verticalai" {}
