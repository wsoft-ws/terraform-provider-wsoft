---
page_title: "wsoft_oauth2_client Resource - wsoft"
description: |-
  An OAuth2/OIDC client application.
---

# wsoft_oauth2_client (Resource)

An OAuth2/OIDC client application owned by the access token's target.

~> Changing any setting of a client re-prompts its users for consent, except for changes to `visibility` alone.

## Example Usage

```terraform
resource "wsoft_oauth2_client" "app" {
  client_name               = "My App"
  redirect_uris             = ["https://example.com/callback"]
  post_logout_redirect_uris = ["https://example.com/"]
  scope                     = "openid profile email offline_access"
}
```

## Schema

### Required

- `client_name` (String) Display name (up to 100 bytes).

### Optional

- `owner` (String) Owner of the client. Defaults to the access token's target (you, or `g/<group id>`). Changing it replaces the client.
- `visibility` (String) `private` (default) or `public`. Public clients need `policy_uri` and `contacts`.
- `scope` (String) Space-separated scopes the client may request. Defaults to `openid offline_access email profile`.
- `grant_types` (List of String) OAuth2 grant types.
- `response_types` (List of String) OAuth2 response types.
- `token_endpoint_auth_method` (String) Client authentication method, e.g. `client_secret_basic`, or `none` for public clients.
- `redirect_uris` (List of String) Allowed redirect URIs.
- `post_logout_redirect_uris` (List of String) Allowed post-logout redirect URIs.
- `contacts` (List of String) Contact email addresses.
- `client_uri` (String) Home page URL.
- `logo_uri` (String) Logo URL.
- `policy_uri` (String) Privacy policy URL.
- `tos_uri` (String) Terms of service URL.
- `backchannel_logout_uri` (String) OIDC back-channel logout URL.

### Read-Only

- `id` (String) The client ID.
- `client_secret` (String, Sensitive) The client secret. Known only for clients created by this provider; empty for public clients.

## Import

```shell
terraform import wsoft_oauth2_client.app <client id>
```

The secret of an imported client is not known to Terraform.
