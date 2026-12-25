---
title: Editor Integration
weight: 62
description: Suggestions, checks, and shell completion while you write templates.
---

ainfra works with the editor you already use. Three parts help you, and each
works without the others:

| Part | What you get |
|---|---|
| Schemas for a YAML language server | Suggestions, explanations, and errors while you type |
| `ainfra editor serve` | The findings of `ainfra doctor` at the right line after you save |
| `ainfra completion` | Commands and options in the terminal |

ainfra never writes the settings of your editor.

## Schemas

Export the schemas of your ainfra version into a new directory of your
repository:

```sh
ainfra schema export --to schemas
```

The directory contains every published schema and `catalog.json`, which names
the files that belong to each schema. After an update of ainfra, delete the
directory and export it again.

### VS Code

Install the extension **YAML** from Red Hat, and add this to
`.vscode/settings.json`:

```json
{
  "yaml.schemas": {
    "./schemas/ainfra.schema.json": "ainfra.yaml",
    "./schemas/template-manifest.schema.json": "ainfra-template.yaml",
    "./schemas/config.schema.json": "ainfra.config.yaml"
  }
}
```

### Neovim

Neovim 0.11 or later and `yaml-language-server` need this in `init.lua`:

```lua
vim.lsp.config('yamlls', {
  cmd = { 'yaml-language-server', '--stdio' },
  filetypes = { 'yaml' },
  root_markers = { '.git' },
  settings = {
    yaml = {
      schemas = {
        ['./schemas/ainfra.schema.json'] = 'ainfra.yaml',
        ['./schemas/template-manifest.schema.json'] = 'ainfra-template.yaml',
        ['./schemas/config.schema.json'] = 'ainfra.config.yaml',
      },
    },
  },
})
vim.lsp.enable('yamlls')
```

## Doctor findings in the editor

`ainfra editor serve --stdio` speaks the Language Server Protocol. The editor
starts it. When you open or save a file, it checks the nearest directory above
it that has an `ainfra-template.yaml` or `ainfra.yaml`, and it stays inside
the folder that is open in the editor. It shows the same findings as
`ainfra doctor template` or `ainfra doctor deployment`.

The server only reads. It starts no OpenTofu or Ansible and uses no
credentials. For a deployment with a SOPS profile, it asks your `sops` for its
version, as doctor does. It checks what is saved, not what you are typing.

### Neovim

```lua
vim.lsp.config('ainfra', {
  cmd = { 'ainfra', 'editor', 'serve', '--stdio' },
  filetypes = { 'yaml', 'markdown', 'terraform' },
  root_markers = { '.git' },
})
vim.lsp.enable('ainfra')
```

### Helix

Add this to `languages.toml`:

```toml
[language-server.ainfra]
command = "ainfra"
args = ["editor", "serve", "--stdio"]

[[language]]
name = "yaml"
language-servers = ["yaml-language-server", "ainfra"]
```

### VS Code

VS Code cannot start a language server without an extension, and ainfra has
none yet. Use the schemas in the editor, and run doctor in the terminal. The
terminal of VS Code opens a position such as `ainfra.yaml:5:3` with a click.

## Read the findings in your own tool

`ainfra doctor template DIRECTORY --format json` gives every finding a stable
`code`. A problem inside a file also has `path`, `line`, and `column`, counted
from 1. `column` counts Unicode characters and is missing when the YAML syntax
itself is wrong.

```json
{
  "code": "AINFRA-E2400",
  "severity": "error",
  "status": "fail",
  "message": "invalid template version \"1.0\"",
  "path": "/work/my-template/ainfra-template.yaml",
  "line": 5,
  "column": 12
}
```

When a file has unknown fields, repeated fields, or values of a wrong type,
`diagnostics` contains all of them, up to 100. Other problems appear one after the other.

## Shell completion

The script only suggests commands, options, fixed values, and file names. It
never starts ainfra.

**Bash**, in `~/.bashrc`:

```sh
source <(ainfra completion bash)
```

The Bash 3.2 of macOS cannot read a script this way. Write it to a file first,
and `source` that file.

**Zsh**, once:

```sh
mkdir -p ~/.zfunc
ainfra completion zsh > ~/.zfunc/_ainfra
```

Then add this to `~/.zshrc`, before any other `compinit`:

```sh
fpath=(~/.zfunc $fpath)
autoload -Uz compinit && compinit
```

**Fish**, once:

```sh
ainfra completion fish > ~/.config/fish/completions/ainfra.fish
```

Create the script again after an update of ainfra. Run IDs are not suggested,
and PowerShell is not supported.
