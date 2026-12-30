# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

A person who writes a template or a deployment sees suggestions while typing
and mistakes at the right line, in the editor they already use. ainfra adds no
second configuration language: the files, the schemas, and the checks are those
that `ainfra doctor` uses.

## How it works

| Need | Solution |
|---|---|
| Suggestions and explanations while typing | `ainfra schema export` writes the schemas of this ainfra version. A YAML language server reads them. |
| Mistakes at the right line | `ainfra doctor --format json` names file, line, and column. |
| Mistakes in the editor after saving | `ainfra editor serve --stdio` gives the doctor findings to any editor that speaks the Language Server Protocol (LSP). |
| Commands in the terminal | `ainfra completion bash`, `zsh`, or `fish` prints a completion script. |

The YAML language server and `ainfra editor serve` complement each other. The
first knows the shape of a file. The second knows what doctor knows, for
example that a referenced file is missing.

## Decisions for the owner

1. **A language server instead of a VS Code extension.** The server is part of
   the ainfra binary, so it always has the matching version and needs no new
   language in this repository. Neovim, Helix, and Emacs start it directly.
   VS Code needs a small extension of its own for that; until then it has
   suggestions through its YAML extension and doctor in the terminal. An own
   VS Code extension would bring TypeScript and its tools into the repository.
   It can follow as a later version and would use the same server.
2. **Checks run on saved files.** Text that is not saved is checked only for
   its shape, by the YAML language server.

## Limits

Doctor reports all wrong field names at once. Of the other problems it reports
the first; the next one appears after that is corrected. A schema registry and
an extension marketplace are not part of this version.
