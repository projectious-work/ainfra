# Variables

## OpenTofu variables

| Name | Type or shape | Required | Default | Valid values and constraints | Sensitive | Description |
|---|---|---|---|---|---|---|
| `region` | `string` | yes | — | `north` or `south` | no | Place of the servers. |
| `count` | `number` | no | `1` | `1` to `5` | no | Number of servers. |
| `image` | `string` | no | `base` | Any image | no | Deprecated since 2.0.0. Use `size`. Removal in 3.0.0. |
| `network` | `string` | no | `a\|b` | Any text | no | Optional network. |
| `size` | `string` | yes | — | `small` or `large` | no | Another description alone is not a change. |

Fields of `network`:

| Field | Meaning |
|---|---|
| zone | Zone of the network |

```sh
# example
| `other` | `string` | yes | — | Any text | no | Not a variable. |
```

## Ansible variables

| Name | Type or shape | Required | Default | Valid values and constraints | Sensitive | Description |
|---|---|---|---|---|---|---|
| `label` | `string` | yes | — | Any text | no | Label of the host. |

## Cross-variable rules

None.

## Examples

None.
