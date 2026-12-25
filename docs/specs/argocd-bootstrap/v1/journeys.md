# Acceptance journeys

Journeys 1 to 10 run with real Ansible, K3s, and Argo CD in local containers,
with a separate Git server. The provider API is simulated.

| # | Journey | Requirements |
|---|---|---|
| 1 | A first deployment with a wrong host key fails in configure with `sync-failed`. The servers and the Kubernetes API still answer. | `ACD-030`, `031` |
| 2 | After the correction, a new plan deploys, and check reports no change. An application from Git runs without a manual step and contains the cluster facts. | `ACD-002`, `004`, `020`, `021`, `024`, `030`, `034` |
| 3 | A commit contains the manifest of the controller with a change and with other host keys. The controller changes itself and keeps the host keys of the template. The next deployment reports no change and keeps the changed controller. | `ACD-025`, `032`, `034`, `035` |
| 4 | The key is replaced in the credential source and at the Git server. The next deployment delivers it, and a later commit arrives in the cluster. | `ACD-023` |
| 5 | The deployment names another branch after the handover. Configure fails with `other-source` and changes nothing. | `ACD-033` |
| 6 | A commit with invalid content does not stop a deployment. | `ACD-033` |
| 7 | Git creates a load balancer service that no controller serves. With `gitops_state: teardown`, configure fails with `resources-left` and names it. | `ACD-040`, `041` |
| 8 | After the service was deleted in the cluster, it does not come back, and the teardown deployment succeeds. The load balancer that K3s serves itself is not listed. | `ACD-040`, `041` |
| 9 | Destroy removes every resource of the simulated provider. | `ACD-045` |
| 10 | The key appears nowhere in run evidence and output. The Git server grants it only read access. | `ACD-007`, `022` |
| 11 | Every variable with a missing or invalid value is refused before a change. | `ACD-005` |
| 12 | Persistent volumes of a storage driver, nodes outside the inventory, and pending load balancers are listed. Local volumes and the load balancers of K3s are not. Retained resources are named and accepted. | `ACD-041`, `042` |
| 13 | Check on a new server and check before the handover change nothing and report a change. | `ACD-008` |
| 14 | A changed shared file fails the local check of the template. The template declares the slot and no variable for the key. | `ACD-001`, `020` |
| 15 | The documentation contains the required statements. | `ACD-043`, `044`, `050` |
| 16 | A cluster with the resource definitions of Flux is refused with `other-controller`. | `ACD-006` |
| 17 | After the bootstrap, every service in the namespace of the controller has the type `ClusterIP`, and no ingress exists there. | `ACD-009` |
