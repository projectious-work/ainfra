# Acceptance journeys

Journeys 1 to 10 run with real Ansible, K3s, and Flux in local containers, with
a separate Git server. The provider API is simulated.

| # | Journey | Requirements |
|---|---|---|
| 1 | A first deployment with a wrong host key fails in configure with `sync-failed`. The servers and the Kubernetes API still answer. | `GOB-030`, `031` |
| 2 | After the correction, a new plan deploys, and check reports no change. An application from Git runs without a manual step and contains the cluster facts. | `GOB-002`, `004`, `020`, `021`, `024`, `030`, `034` |
| 3 | A commit changes the controller itself. The next deployment reports no change and keeps the changed controller. | `GOB-032`, `034`, `035` |
| 4 | The key is replaced in the credential source and at the Git server. The next deployment delivers it, and a later commit arrives in the cluster. | `GOB-023` |
| 5 | The deployment names another branch after the handover. Configure fails with `other-source` and changes nothing. | `GOB-033` |
| 6 | A commit with invalid content does not stop a deployment. | `GOB-033` |
| 7 | Git creates a load balancer service that no controller serves. With `gitops_state: teardown`, configure fails with `resources-left` and names it. | `GOB-040`, `041` |
| 8 | After the service was deleted in the cluster, it does not come back, and the teardown deployment succeeds. The load balancer that K3s serves itself is not listed. | `GOB-040`, `041` |
| 9 | Destroy removes every resource of the simulated provider. | `GOB-045` |
| 10 | The key appears nowhere in run evidence and output. The Git server grants it only read access. | `GOB-007`, `022` |
| 11 | Every variable with a missing or invalid value is refused before a change. | `GOB-005` |
| 12 | Persistent volumes of a storage driver, nodes outside the inventory, and pending load balancers are listed. Local volumes and the load balancers of K3s are not. Retained resources are named and accepted. | `GOB-041`, `042` |
| 13 | Check on a new server and check before the handover change nothing and report a change. | `GOB-008` |
| 14 | A changed shared file fails the local check of the template. The template declares the slot and no variable for the key. | `GOB-001`, `020` |
| 15 | The documentation contains the required statements. | `GOB-043`, `044`, `050` |
