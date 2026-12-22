---
page_title: "wsoft_group_member Resource - wsoft"
description: |-
  A user's membership in a group.
---

# wsoft_group_member (Resource)

A user's membership in a group the access token reaches. Needs the `wsoft:group:members:write` scope, or `wsoft:group:members:admin` for `role = "admin"`.

~> Group members can change the group's applications, so a token that adds members can hand that out. Choose these scopes only when needed.

## Example Usage

```terraform
resource "wsoft_group_member" "yaken_rokuosan" {
  group_id           = wsoft_group.yaken.id
  wsoft_account_name = "rokuosan"
  role               = "member"
}
```

## Schema

### Required

- `wsoft_account_name` (String) The user's WSOFT account name (case-insensitive). Changing it replaces the membership.

### Optional

- `group_id` (String) The group. Defaults to the access token's group. Changing it replaces the membership.
- `role` (String) `member` (default) or `admin`. Changing it promotes or demotes in place. The token's own issuer cannot be demoted, and the last admin cannot be removed.

### Read-Only

- `id` (String) `<group_id>/<user_id>`.
- `user_id` (String) The user's ID.

## Import

```shell
terraform import wsoft_group_member.yaken_rokuosan <group_id>/rokuosan
# or, for the token's own group
terraform import wsoft_group_member.someone rokuosan
```
