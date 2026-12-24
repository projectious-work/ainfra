# Acceptance journeys

Every journey uses the compiled binary. "Nowhere" means: not in arguments,
standard output, standard error, logs, run records, or the deployment. Raw
engine evidence is excluded.

| # | Journey | Requirements |
|---|---|---|
| 1 | A template without slots deploys with `HCLOUD_TOKEN` as before. | `DCRED-005`, `DCRED-044` |
| 2 | A template declares `hcloud-api` without a binding. The deployment runs with `HCLOUD_TOKEN`; a second credential variable set in the shell does not reach OpenTofu. | `DCRED-001`, `003`, `005`, `011`, `020`, `030`, `032`, `043` |
| 3 | Invalid contracts are refused before any child starts: duplicate slot, reserved destination, wrong phase, unknown slot in a binding, unknown profile, profile in `ainfra.config.yaml`, group-writable profile file. | `DCRED-002`, `003`, `004`, `010`, `012`, `014`, `015`, `060` |
| 4 | A user profile replaces a system profile of the same name completely. | `DCRED-013` |
| 5 | A SOPS value deploys and destroys. The value appears nowhere. Changing the encrypted file stops apply with exit code 5; with `allowRotation: true` it runs. Changing the key list stops it in both cases. | `DCRED-021`, `022`, `026`, `036`, `040` to `042` |
| 6 | An OpenBao KV value deploys and destroys with a token file and with JWT. ainfra revokes the token it obtained and leaves the token from the file. | `DCRED-023` to `025`, `053` |
| 7 | An OpenBao dynamic secret is renewed during a long apply and its lease is revoked afterwards. | `DCRED-025`, `051`, `053` |
| 8 | A lease that is too short stops before the engine. A failing renewal interrupts apply, exits with code 6, and requires inspection. A failing revocation is reported and keeps the outcome. | `DCRED-050`, `052`, `054` |
| 9 | OpenBao refuses: a certificate that is not trusted, plain HTTP to a remote address, a redirect to another origin, and a missing field. No engine starts. | `DCRED-023`, `025`, `030` |
| 10 | File delivery: the file is private while OpenTofu runs and gone after success, failure, and interruption. After `SIGKILL` the next `ainfra doctor environment` removes it. | `DCRED-033` to `035` |
| 11 | An Ansible slot reaches Ansible Runner and not OpenTofu. | `DCRED-003`, `032` |
| 12 | Through MCP, an acquisition failure leaves the approval usable. The resource `ainfra://credentials/v1` lists providers and no profile, and no result contains an address or path. | `DCRED-015`, `031`, `061` |
| 13 | The Hetzner baseline deploys and destroys against the simulated API with journeys 2, 5, and 6. | `DCRED-062` |
