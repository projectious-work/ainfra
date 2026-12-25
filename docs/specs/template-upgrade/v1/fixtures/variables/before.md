# Variables

## OpenTofu variables

| Name | Type or shape | Required | Default | Valid values and constraints | Sensitive | Description |
|---|---|---|---|---|---|---|
| `count` | `number` | no | `1` | `1` to `3` | no | Number of servers. |
| `image` | `string` | no | `base` | Any image | no | Image of the servers. |
| `legacy_name` | `string` | no | `x` | Any text | no | Old name. |
| `size` | `string` | no | `small` | `small` or `large` | no | Size of the servers. |

## Ansible variables

None.

## Cross-variable rules

None.

## Examples

None.
