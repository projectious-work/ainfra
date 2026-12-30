# Only approved providers and templates from the company. A teardown stays
# possible.
package ainfra

approved := {"registry.opentofu.org/hetznercloud/hcloud"}

violations contains {
	"rule": "approved-providers",
	"message": sprintf("the provider %s is not approved", [change.provider]),
} if {
	input.intent == "apply"
	some change in input.plan.resources
	not change.provider in approved
}

violations contains {
	"rule": "company-template",
	"message": "the template is not from the company repository",
} if {
	input.intent == "apply"
	not startswith(input.template.source, "git::https://github.com/example/")
}

decision := {"schemaVersion": 1, "decision": "allow", "violations": []} if count(violations) == 0

decision := {"schemaVersion": 1, "decision": "deny", "violations": violations} if count(violations) > 0
