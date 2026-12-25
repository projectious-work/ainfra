# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

A newer version of a template can ask for more than the old one. The Hetzner
template is the real example: since it declares the credential slot
`hcloud-api`, a deployment needs `spec.credentialBindings`. Today the operator
learns this only when `ainfra plan` fails after the update. This version shows
what changes **before** the update, says what to do, and can enter the
missing binding.

## How it works

1. The operator sets the new `ref` in `ainfra.yaml`.
2. `ainfra template update --preview` compares the locked template with the new
   one. It writes neither the lock nor `ainfra.yaml`.
3. The result lists findings. `required` means that the next plan would fail.
   `review` means that a person should look at it.
4. `--bind hcloud-api=hetzner-operator` enters a missing binding.
5. `ainfra template update` updates the lock and repeats the findings.

`ainfra template migrate`, which `ainfra@v2` describes and which was missing on
the command line, reports for template authors which newer parts of the
contract a template does not use yet.

## Decisions for the owner

1. **An update with open `required` findings is not blocked.** It changes only
   the lock, and the next plan refuses safely. The alternative is to refuse the
   update until everything is resolved.
2. **ainfra may edit `ainfra.yaml`, but only for `--bind`.** It only adds
   lines and never changes or removes a binding. The alternative is to
   print the lines for the operator to copy.
3. **Changes to input variables come from `docs/variables.md`.** `ainfra@v2`
   requires this table in every template. ainfra does not read OpenTofu code and
   does not see whether the deployment sets a variable.
4. **Nothing is deprecated yet.** Result version 1 and templates without
   credential slots stay supported without a warning.

5. **A new slot needs a new major version of a template, from now on.** The
   Hetzner template added its slot in 1.1.0 and keeps this number, because no
   stable ainfra release contains it.

## Limits

The preview knows the contract of the template, not its resources. Only the
reviewed OpenTofu plan shows what happens to servers.
