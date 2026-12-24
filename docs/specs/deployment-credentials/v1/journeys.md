# Acceptance journeys

Every journey uses the compiled binary. "Nowhere" means: not in arguments,
standard output, standard error, logs, run records, or the deployment. Raw
engine evidence is excluded.

| # | Journey | Requirements |
|---|---|---|
| 1 | A template without slots, and a plan record without `credentials`, work with `HCLOUD_TOKEN` as before. The same record is refused with exit code 5 once the template has slots. | `DCRED-001`, `002`, `009`, `044` |
| 2 | A slot bound to an `environment` profile deploys and destroys. Each child records its environment: only the children of the declared phases see the value, and another credential variable of the shell reaches none. An unset and an empty variable fail before the engine. | `DCRED-005`, `007`, `009`, `020`, `030`, `035`, `043` |
| 3 | Refused before any child starts: every document in `fixtures/invalid/`, each reserved destination, a needed slot without binding, a binding for an unknown slot, and an unknown profile. `doctor deployment` reports the same problems. | `DCRED-006`, `008`, `010`, `011`, `060` |
| 4 | Refused with exit code 4: profiles in `ainfra.config.yaml`, in an explicit file inside the deployment, in a file or directory writable by the group, and in a file of another user. `doctor environment` lists the first case as rejected setting. | `DCRED-012`, `014`, `015` |
| 5 | A user profile replaces a system profile of the same name completely. | `DCRED-013` |
| 6 | A SOPS value with an age key deploys and destroys and appears nowhere, also not in an encoded form that the engine prints. Apply stops with exit code 5 after each of: changed encrypted file, changed key list, changed `sops` executable. A hanging `sops` ends after 60 seconds. | `DCRED-021` to `023`, `039` to `042`, `045` |
| 7 | Values with 7 bytes, more than 64 KiB, a NUL byte, and an inner line break are refused. A trailing line break is removed. | `DCRED-028` |
| 8 | An OpenBao KV value deploys and destroys with a token file and with JWT through a symbolic link. ainfra revokes the token it obtained directly after the read and leaves the token from the file. | `DCRED-025` to `027`, `031`, `050` |
| 9 | After planning with OpenBao, apply stops with exit code 5 after each of: other profile name, provider, delivery, role, policies, secret path, and KV version. With `allowRotation: true`, only the KV version may differ. | `DCRED-040` to `042` |
| 10 | A dynamic secret is renewed during a long apply; lease and obtained token are revoked afterwards. A token from a file is neither renewed nor revoked. | `DCRED-027`, `051`, `052`, `054` |
| 11 | A lease that is too short stops before the engine. A failing renewal interrupts apply, exits with code 6, and requires inspection; during plan it discards the run. A failing revocation and a failing file removal after a successful apply give `ok: false`, `executionOutcome: succeeded`, and exit code 1. | `DCRED-051`, `053`, `055`, `056` |
| 12 | OpenBao is refused with an untrusted certificate, plain HTTP to a remote address, a redirect, a missing field, and a field that is not a string. No engine starts, and the plan can be applied after the source is repaired. | `DCRED-024`, `025`, `027`, `034` |
| 13 | The delivered file is private while OpenTofu runs and gone after success, failure, and interruption. After `SIGKILL`, `doctor environment` reports the directory and changes nothing, `--reconcile` removes it, and so does the next delivering command. A directory of a running command stays. | `DCRED-036` to `038` |
| 14 | Deploy with OpenTofu and Ansible slots: each value reaches only its engine. If the Ansible source fails before apply, no infrastructure is created. If it fails after apply, the configure stage is failed and inspection is required. | `DCRED-007`, `033`, `034` |
| 15 | Through MCP, a failing source leaves the approval usable for apply, configure, deploy, and destroy. No result contains an address or path. `ainfra://credentials/v1` equals the example. | `DCRED-015`, `032`, `061` |
| 16 | The Hetzner baseline deploys and destroys against the simulated API with an `environment`, a SOPS, and an OpenBao profile. Its documentation contains the required statements. | `DCRED-062`, `063` |
