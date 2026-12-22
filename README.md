# terraform-provider-wsoft
A Terraform provider for managing WSOFT account resources, such as OAuth2/OIDC client applications

**English** | [Japanese](./README-ja.md)

## What's this?
This is a Terraform provider that lets you manage resources of your WSOFT account as code. It handles OAuth2/OIDC client applications (`wsoft_oauth2_client`), groups (`wsoft_group`) and group members (`wsoft_group_member`): you can create, update, delete and import them with Terraform instead of the settings page.

The provider works with an access token issued in your WSOFT account. The token decides which owner the provider manages: you, or a group you administer. It can only touch applications owned by that owner.

## Usage
First, create an access token in the WSOFT account settings (開発者向け > アクセストークン). Choose the target and the scopes, then copy the token (`wsoft_pat_...`) with 新しいトークンを発行してコピー. Set it to the `WSOFT_PAT` environment variable and run Terraform.

```terraform
terraform {
  required_providers {
    wsoft = {
      source = "wsoft-ws/wsoft"
    }
  }
}

provider "wsoft" {}

resource "wsoft_oauth2_client" "app" {
  client_name   = "My App"
  redirect_uris = ["https://example.com/callback"]
}

output "client_secret" {
  value     = wsoft_oauth2_client.app.client_secret
  sensitive = true
}
```

The provider settings are as follows:

**endpoint**
The base URL of the WSOFT account service. It can also be set with the `WSOFT_ENDPOINT` environment variable. The default value is `https://accounts.wsoft.ws`.

**token**
The access token (`wsoft_pat_...`). It can also be set with the `WSOFT_PAT` environment variable. Creating, updating and deleting applications needs the `wsoft:account:clients:write` scope; `wsoft:account:clients:read` is enough for `terraform plan`.

With a token for a group, you can also manage the groups under it and their members:

```terraform
data "wsoft_group" "wsoft" {
  path = "g/wsoft"
}

resource "wsoft_group" "yaken" {
  name        = "yaken"
  description = "Yaken"
  parent_id   = data.wsoft_group.wsoft.id
}

resource "wsoft_group_member" "yaken_rokuosan" {
  group_id           = wsoft_group.yaken.id
  wsoft_account_name = "rokuosan"
  role               = "member"
}
```

This needs the `wsoft:group:write` and `wsoft:group:members:write` scopes (`wsoft:group:members:admin` to make someone an admin). The token reaches its own group and the groups under it; new top-level groups are made in the settings page.

To manage more than one top-level group, issue a token per group and declare the provider once per token with `alias`.

Note that changing any setting of an application re-prompts its users for consent, except for changes to `visibility` alone. The `client_secret` is kept in the state only for applications created by this provider; it is unknown for imported ones.

See [docs/](./docs/) for every attribute.

## Security
If you find a vulnerability, please do not open a public issue. Report it to [security@wsoft.ws](mailto:security@wsoft.ws) instead.

## License
This software is released under the [The MIT License](./LICENSE).

Copyright (c) 2026 WSOFT  
Released under the [MIT license](./LICENSE)
