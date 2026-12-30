# Acceptance journeys

Journeys 1 to 6 need no Azure account. Journeys 2 to 5 use the compiled binary,
the locked provider, and a simulated Azure API.

| # | Journey | Requirements |
|---|---|---|
| 1 | The template passes `ainfra doctor template`, OpenTofu validation, and the Ansible syntax check. Plans with a mocked provider show the defaults, the zones, the image of an Arm size, closed ingress, and the refusal of every kind of invalid value. | `AZB-001`, `002`, `012`, `013`, `020` to `022`, `062` |
| 2 | Three servers, one worker, and a bastion are applied. The inventory contains the four nodes with private addresses only. A second plan is empty. Removing the bastion leaves none of its resources. Destroy leaves nothing at the provider. | `AZB-003`, `004`, `010`, `014`, `015`, `040`, `042` |
| 3 | Azure limits the rate twice while machines are created. The apply succeeds. | `AZB-041` |
| 4 | One machine is refused for lack of capacity. The apply fails, and a new plan and apply complete the deployment. Destroy leaves nothing. With a foreign resource in the group, destroy fails and keeps it. | `AZB-041`, `042` |
| 5 | The deployment is handed over with the target `cluster`, for an AMD64 and an Arm size. A wrong client secret stops the plan and does not appear in the output. | `AZB-005`, `060` |
| 6 | In network namespaces with the rules loaded, a pod reaches external addresses, Azure DNS, the Kubernetes API, and the kubelet, and nothing else on nodes and platform addresses. | `AZB-021`, `023`, `024` |
| 7 | In containers with real Ansible and K3s, all nodes join, a second configuration changes nothing, and workers run. | `AZB-030` to `032` |
| 8 | With cost approval, on real Azure: plan, apply, verify host keys from the boot log, configure, empty check, tunnel access, bastion removal, destroy, and `az group exists` returns `false`. | all, `AZB-051` |
| 9 | The README contains the required statements. | `AZB-050` |
