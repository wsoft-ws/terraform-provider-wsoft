terraform {
  required_providers {
    wsoft = {
      source = "wsoft-ws/wsoft"
    }
  }
}

# The token is read from the WSOFT_PAT environment variable.
provider "wsoft" {}
