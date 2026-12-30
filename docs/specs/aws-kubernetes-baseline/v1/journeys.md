# Acceptance journeys

Journeys 1 to 6 use the compiled binary, the locked provider, and a simulated
AWS API.

| # | Journey | Requirements |
|---|---|---|
| 1 | Three servers, one worker, and the bastion are planned and applied. All resources have their tags. The inventory has four hosts with private addresses. A second plan is empty. | `AWSK-001` to `003`, `010` to `013`, `040` |
| 2 | The bastion is disabled. The next apply removes only its resources. Destroy then leaves nothing behind. | `AWSK-012`, `014`, `041` |
| 3 | The second server fails because of a quota. A new plan and apply complete the deployment, and destroy leaves nothing behind. | `AWSK-014`, `015` |
| 4 | One zone with an ARM64 image gives a target with the platform `arm64`. | `AWSK-004`, `011` |
| 5 | Planning is refused, and nothing is created, for another account, an unknown image, Debian 12, and an image with the wrong architecture. | `AWSK-020`, `021` |
| 6 | Every API action of journeys 1 and 2 is in the documented permission list. | `AWSK-046` |
| 7 | Plans with a simulated provider refuse every value outside its constraint. The default plan has no public ingress, encrypted volumes, and protected metadata. | `AWSK-005`, `041` to `043`, `045` |
| 8 | The rendered node firewall runs in network namespaces: pods reach the resolver address, but not port 53 of their node. | `AWSK-030`, `031` |
| 9 | Live, after cost approval: apply, configure, a configure check without changes, pods that resolve internal and external names, tunnel access after bastion removal, destroy, and an empty query by tag. | all |
