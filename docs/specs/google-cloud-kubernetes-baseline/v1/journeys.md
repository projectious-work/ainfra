# Acceptance journeys

Journeys 2 to 5 use the compiled ainfra binary, OpenTofu, and the real Google
provider against a simulated Compute Engine API.

| # | Journey | Requirements |
|---|---|---|
| 1 | Offline, `ainfra doctor template` accepts the template. Every refused value of `[[input]]` fails the plan. An Arm machine type selects the Arm image. | `GCK-002`, `003`, `015`, `030`, `031` |
| 2 | Plan and apply with three control-plane servers, one worker, and the bastion create exactly the expected resources. Output and inventory contain the four nodes with private addresses. A second plan is empty. | `GCK-001`, `010`, `016`, `040`, `041` |
| 3 | The nodes have no public address and no service account, carry the key of the operator, and use three zones. The firewall rules of the network equal `[[ingress]]`. | `GCK-011`, `012`, `014`, `020`, `021` |
| 4 | Turning the bastion off removes only its server, disk, and firewall rule. Destroy leaves nothing behind. | `GCK-013`, `041` |
| 5 | A rate limit is retried. After a zone without capacity, and after an exhausted quota, apply fails; a new plan and apply complete the deployment, and destroy removes everything. | `GCK-042` |
| 6 | In network namespaces, a pod reaches DNS on the metadata address and no other port of it. It reaches other pods, external addresses, and ports 6443 and 10250 of nodes, but not SSH or etcd. The private network cannot open a connection to a pod, and rules of other programs stay. | `GCK-023` |
| 7 | With approved cost, in a disposable project and with only the documented roles: deploy, compare the host keys, run configure again without change, reach a pod and the internet from a pod, remove the bastion, destroy, and find no resource with the documented commands. | all |
