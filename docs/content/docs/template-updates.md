---
title: Template Updates
weight: 62
description: See what a newer template needs before you update a deployment.
---

A newer version of a template can need more than the old one, for example a
credential that your deployment does not name yet. Look at the update before you
make it.

The example is the Hetzner K3s template. Since it declares the credential slot
`hcloud-api`, a deployment must bind this slot to a
[credential profile](/docs/deployment-credentials/).

1. Set the new `ref` in `ainfra.yaml`.
2. Look at the update. This command changes no file of the deployment:

   ```sh
   ainfra template update ./deployments/production --preview
   ```

   ```text
   version 1.0.0 to 1.1.0
   [required] credential.unbound: the template needs the credential "hcloud-api" ...
   [review] result.version: the result format changes from version 1 to 2
   not ready: 'ainfra plan' fails until every required item is resolved
   ```

3. Define the profile in your user configuration, if it does not exist yet.
4. Update, and enter the missing binding:

   ```sh
   ainfra template update ./deployments/production --bind hcloud-api=hetzner-operator
   ```

5. Create a new plan and review it. Plans from before the update are stale.

   ```sh
   ainfra plan ./deployments/production
   ```

The preview compares the contracts of two templates. It does not know what
happens to your servers, so it does not replace the review of the OpenTofu
plan.

## What the actions mean

| Action | Meaning |
|---|---|
| `required` | The next plan fails until you resolve it. |
| `review` | Something changed that can affect the deployment. |
| `none` | Information only. |

An update with open `required` items is allowed. It changes only
`ainfra.lock`, and the next plan refuses safely.

Changes to variables come from the tables in `docs/variables.md` of the
template. ainfra does not read your variable files, so it cannot tell whether a
variable is already set.

When the old template is no longer in the cache, the result says
`candidate-only`. It then lists what the new template needs, but not what
changed. Run `ainfra template lock` before you change the `ref` to restore the
cache.

## What `--bind` changes

`--bind SLOT=PROFILE` inserts lines into `ainfra.yaml` and keeps every existing
line. With `--preview` it only shows the change. It never replaces or removes a
binding. If ainfra cannot insert the lines safely, it refuses and you add the
binding by hand:

```yaml
spec:
  credentialBindings:
    hcloud-api: hetzner-operator
```

An agent sees the same findings through `ainfra_template_plan`, but it cannot
request a binding there. The operator decides which credential a template gets.

## For template authors

`ainfra template migrate ./my-template --to v1` names newer parts of the
contract that a template does not use yet. The contract has only version `v1`,
so there is no automatic change, and `--write` changes nothing.

A new credential slot or a new required variable breaks existing deployments.
Raise the major version of the template for it, and describe the change in the
README. Mark a variable that you want to remove in its row of
`docs/variables.md`, in this form:

```text
Deprecated since 2.1.0. Use `new_name`. Removal in 3.0.0.
```

The second and third sentence are optional. Deployments then see the deprecation
in the preview.
