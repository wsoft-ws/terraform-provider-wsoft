---
page_title: "wsoft_group Resource - wsoft"
description: |-
  A group.
---

# wsoft_group (Resource)

A group. Needs an access token for a group, with the `wsoft:group:write` scope (`wsoft:group:read` is enough for `terraform plan`).

The token reaches its own group and the groups under it. It can create groups under its group, and update or delete them. Its own group can be managed too, by importing it; the token cannot delete its own group. New top-level groups are made in the WSOFT account settings.

## Example Usage

```terraform
data "wsoft_group" "wsoft" {
  path = "g/wsoft"
}

resource "wsoft_group" "design" {
  name        = "design"
  description = "Design"
  parent_id   = data.wsoft_group.wsoft.id
}
```

## Schema

### Required

- `name` (String) The name under its parent (letters, digits, `-` and `_`). Changing it replaces the group.

### Optional

- `description` (String) The description.
- `parent_id` (String) The parent group. Leave it out for a top-level group. Changing it replaces the group.

### Read-Only

- `id` (String) The group ID.
- `path` (String) The full path, e.g. `wsoft/design`.

## Import

By ID or by path:

```shell
terraform import wsoft_group.design g/wsoft/design
```
