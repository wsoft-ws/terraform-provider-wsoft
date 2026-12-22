---
page_title: "wsoft_group Data Source - wsoft"
description: |-
  Looks up a group by ID or path.
---

# wsoft_group (Data Source)

Looks up a group the access token can see (its own group and the groups under it), by ID or path. Needs the `wsoft:group:read` scope.

## Example Usage

```terraform
data "wsoft_group" "wsoft" {
  path = "g/wsoft"
}
```

## Schema

### Optional

- `id` (String) The group ID. Set this or `path`.
- `path` (String) The full path, e.g. `wsoft/design` (a leading `g/` is allowed). Set this or `id`.

### Read-Only

- `name` (String) The name under its parent.
- `description` (String) The description.
- `parent_id` (String) The parent group; null for a top-level group.
