---
page_title: "WSOFT Provider"
description: |-
  Manage WSOFT account resources, such as OAuth2/OIDC client applications.
---

# WSOFT Provider

Manages resources of your WSOFT account with an access token.

Create an access token in the WSOFT account settings (Developer > Access tokens).
The token decides which owner the provider manages: you, or a group you administer.
The scopes on the token decide what the provider may do:

| Resources | Scopes |
| --- | --- |
| `wsoft_oauth2_client` | `wsoft:account:clients:read` / `write` |
| `wsoft_group` | `wsoft:group:read` / `write` (group tokens only) |
| `wsoft_group_member` | `wsoft:group:members:read` / `write` / `admin` (group tokens only) |

`read` is enough for `terraform plan`. A group token reaches its own group and the groups under it.

## Example Usage

```terraform
terraform {
  required_providers {
    wsoft = {
      source = "wsoft-ws/wsoft"
    }
  }
}

# The token is read from the WSOFT_PAT environment variable.
provider "wsoft" {}
```

## Schema

### Optional

- `endpoint` (String) Base URL of the WSOFT account service. Defaults to the `WSOFT_ENDPOINT` environment variable, then `https://accounts.wsoft.ws`.
- `token` (String, Sensitive) Access token (`wsoft_pat_...`). Defaults to the `WSOFT_PAT` environment variable.
