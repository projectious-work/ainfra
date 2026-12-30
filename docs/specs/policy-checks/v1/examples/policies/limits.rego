# At most five new servers, and no replaced server without a new decision.
package ainfra

violations contains {
	"rule": "server-limit",
	"message": sprintf("the plan creates %d servers, at most 5 are allowed", [servers]),
} if {
	servers := sum([change.count |
		some change in input.plan.resources
		change.type == "hcloud_server"
		change.action == "create"
	])
	servers > 5
}

violations contains {
	"rule": "no-replacement",
	"message": sprintf("the plan replaces %s", [change.type]),
} if {
	some change in input.plan.resources
	change.type == "hcloud_server"
	change.action == "replace"
}

decision := {"schemaVersion": 1, "decision": "allow", "violations": []} if count(violations) == 0

decision := {"schemaVersion": 1, "decision": "deny", "violations": violations} if count(violations) > 0
