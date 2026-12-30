# Overview

This page is explanatory. The contract is in [requirements.md](requirements.md).

## Goal

A company wants rules such as "never replace a server without a review" or "at
most five servers" to apply to every deployment. Today a person has to notice a
violation while reading a plan. With this version, a program that the operator
chooses decides before ainfra publishes a plan or changes infrastructure.
ainfra enforces the decision and does not have a policy language of its own.

## How it works

1. The operator names one or more **policy checks** in the own configuration:
   a program, its arguments, and the **gates** `plan`, `apply`, or `destroy`.
2. At a gate, ainfra starts the program and gives it one JSON document: the
   deployment, the template, digests, and what the plan does, counted by
   resource type. It contains no values of variables or resources.
3. The program answers with `allow` or `deny` and the violated rules.
4. Only `allow` from every check continues. Everything else stops ainfra
   before it changes anything.

Open Policy Agent works without a helper program:

```sh
opa eval --stdin-input --format=raw --data /etc/ainfra/rules.rego data.ainfra.decision
```

## Decisions for the owner

1. **Any program instead of a built-in engine.** A small JSON contract works
   with Open Policy Agent, a script, or a later engine. The alternative, OPA as
   a fixed part of ainfra, would be easier to set up but binds ainfra to one
   policy language.
2. **No values.** A policy sees `hcloud_server`, `create`, and `3`, but not the
   region or size of a server, because such values can be secret. The
   alternative is a list of attributes that the operator releases. It needs its
   own rules for secrets and is better a later version.
3. **No answer means no.** A missing program, a timeout, or an invalid answer
   stops the operation.
4. **No switch to ignore a check.** In an emergency, the operator changes the
   own configuration. The gate `destroy` is separate. The gate `plan` also sees
   destroy plans, so a rule that must not block a teardown tests `intent`.

## Limits

The checks protect against mistakes and unnoticed violations. They do not
protect against an operator, or an agent with the rights of the operator, who
changes the configuration. They cover changes through ainfra only.

## Verification without external cost

All journeys use small local programs, the simulated provider API, and Open
Policy Agent as a local program.
