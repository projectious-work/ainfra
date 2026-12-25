package migration

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/template"
)

const (
	engineTofu    = "tofu"
	engineAnsible = "ansible"
)

// Action says what an operator has to do about a finding.
type Action string

const (
	// ActionRequired means that the next plan fails without a change.
	ActionRequired Action = "required"
	// ActionReview means that a person should look at the change.
	ActionReview Action = "review"
	// ActionNone means that the finding is only information.
	ActionNone Action = "none"
)

// The findings of template-upgrade@v1.
const (
	findingName              = "template.name"
	findingVersion           = "template.version"
	findingEngine            = "engine.changed"
	findingUnbound           = "credential.unbound"
	FindingUndeclared        = "credential.undeclared"
	findingUnknownProfile    = "credential.unknown-profile"
	findingCredential        = "credential.changed" // #nosec G101 -- name of a finding
	findingInventory         = "result.inventory"
	findingResultVersion     = "result.version"
	findingUnreadable        = "variable.unreadable"
	findingRequiredVariable  = "variable.required"
	findingRemovedVariable   = "variable.removed"
	findingChangedVariable   = "variable.changed"
	findingAddedVariable     = "variable.added"
	findingDeprecated        = "variable.deprecated"
	findingCredentialFeature = "feature.credential-slots" // #nosec G101 -- name of a finding
	findingResultFeature     = "feature.result-version-2"
)

// findingOrder is the order of the catalog and thereby of every result.
var findingOrder = []string{
	findingName, findingVersion, findingEngine, findingUnbound, FindingUndeclared,
	findingUnknownProfile, findingCredential, findingInventory, findingResultVersion,
	findingUnreadable, findingRequiredVariable, findingRemovedVariable, findingChangedVariable,
	findingAddedVariable, findingDeprecated, findingCredentialFeature, findingResultFeature,
}

// Finding is one difference or need. It never repeats free text of a template.
type Finding struct {
	ID         string `json:"id"`
	Subject    string `json:"subject"`
	Action     Action `json:"action"`
	Message    string `json:"message"`
	NextAction string `json:"nextAction,omitempty"`
}

// Comparison describes the move of one deployment to a candidate template.
type Comparison struct {
	// Locked is nil when the locked template is not available.
	Locked        *template.Contract
	LockedVersion string
	Candidate     template.Contract
	SameContent   bool
	Bindings      map[string]string
	// Profiles is nil when the configuration of the operator is unknown.
	Profiles map[string]credential.Profile
}

// Compare lists the findings in the order of the catalog.
func Compare(comparison Comparison) []Finding {
	collected := findings{}
	candidate := readFacts(comparison.Candidate)
	collected.version(comparison)
	collected.bindings(comparison)
	collected.deprecations(candidate)
	if comparison.Locked == nil && !comparison.SameContent {
		collected.unreadable(candidate)
	}
	if comparison.Locked != nil && !comparison.SameContent {
		collected.contract(*comparison.Locked, comparison.Candidate)
		collected.facts(readFacts(*comparison.Locked), candidate)
	}
	return collected.sorted()
}

type findings []Finding

func (list *findings) add(id, subject string, action Action, next, format string, arguments ...any) {
	*list = append(*list, Finding{ID: id, Subject: subject, Action: action,
		Message: fmt.Sprintf(format, arguments...), NextAction: next})
}

func (list findings) sorted() []Finding {
	slices.SortStableFunc(list, func(left, right Finding) int {
		return cmp.Or(
			cmp.Compare(slices.Index(findingOrder, left.ID), slices.Index(findingOrder, right.ID)),
			cmp.Compare(left.Subject, right.Subject))
	})
	return append([]Finding{}, list...)
}

func (list *findings) version(comparison Comparison) {
	from, to := comparison.LockedVersion, comparison.Candidate.Version
	if comparison.SameContent {
		return
	}
	switch order := compareVersions(from, to); {
	case order == 0:
		list.add(findingVersion, to, ActionReview,
			"Ask the author of the template what changed, and review the next plan carefully.",
			"the content of the template changed, but its version is still %s", to)
	case order > 0:
		list.add(findingVersion, to, ActionReview,
			"Check that the older version is intended, and review the next plan carefully.",
			"the version goes back from %s to %s", from, to)
	case breakingVersion(from, to):
		list.add(findingVersion, to, ActionReview,
			"Read the migration guide in the README of the template before you apply a plan.",
			"the version changes from %s to %s, which can break a deployment", from, to)
	}
}

func (list *findings) bindings(comparison Comparison) {
	declared := map[string]bool{}
	for _, slot := range comparison.Candidate.Credentials {
		declared[slot.Name] = true
		profile, bound := comparison.Bindings[slot.Name]
		if !bound {
			list.add(findingUnbound, slot.Name, ActionRequired,
				fmt.Sprintf("Rerun 'ainfra template update' with --bind %s=PROFILE, where PROFILE is a credential profile of your configuration.", slot.Name),
				"the template needs the credential %q for %s in the phases %s, but the deployment does not bind it",
				slot.Name, slot.Engine, strings.Join(slot.Phases, ", "))
			continue
		}
		if comparison.Profiles == nil {
			continue
		}
		if _, known := comparison.Profiles[profile]; !known {
			list.add(findingUnknownProfile, slot.Name, ActionRequired,
				fmt.Sprintf("Define %q in credentialProfiles of your user configuration.", profile),
				"the credential %q is bound to the profile %q, which the configuration does not define", slot.Name, profile)
		}
	}
	for name := range comparison.Bindings {
		if !declared[name] {
			list.add(FindingUndeclared, name, ActionRequired,
				"Remove this entry from spec.credentialBindings in ainfra.yaml.",
				"the deployment binds the credential %q, which the template does not declare", name)
		}
	}
}

func (list *findings) contract(locked, candidate template.Contract) {
	if locked.Name != candidate.Name {
		list.add(findingName, candidate.Name, ActionReview,
			"Check that the source in ainfra.yaml names the intended template.",
			"the template is now %q instead of %q", candidate.Name, locked.Name)
	}
	list.engine(engineTofu, locked.Tofu.Version, candidate.Tofu.Version)
	list.engine(engineAnsible, ansibleVersion(locked), ansibleVersion(candidate))
	before := map[string]credential.Slot{}
	for _, slot := range locked.Credentials {
		before[slot.Name] = slot
	}
	for _, slot := range candidate.Credentials {
		old, known := before[slot.Name]
		if known && (old.Engine != slot.Engine || old.Delivery != slot.Delivery || !sameElements(old.Phases, slot.Phases)) {
			list.add(findingCredential, slot.Name, ActionReview,
				"Check that the bound credential still has the right permissions for this use.",
				"the engine, phases, or delivery of the credential %q changed", slot.Name)
		}
	}
	if locked.Inventory != candidate.Inventory {
		list.add(findingInventory, "inventory", ActionReview,
			"Check whether hosts are still configured the way you expect.",
			"the inventory output changed%s", change(outputPattern, locked.Inventory, candidate.Inventory))
	}
}

var (
	rangePattern  = regexp.MustCompile(`^[0-9A-Za-z.<>=!~^, |*+-]{1,64}$`)
	outputPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)
	wordPattern   = regexp.MustCompile(`[A-Za-z]{6}`)
)

// change describes two values, unless one of them could be free text.
func change(pattern *regexp.Regexp, from, to string) string {
	for _, value := range []string{from, to} {
		if !pattern.MatchString(value) || pattern == rangePattern && wordPattern.MatchString(value) {
			return ""
		}
	}
	return fmt.Sprintf(" from %q to %q", from, to)
}

func ansibleVersion(contract template.Contract) string {
	if contract.Ansible == nil {
		return ""
	}
	return contract.Ansible.Version
}

func (list *findings) engine(name, from, to string) {
	if from == to {
		return
	}
	const next = "Check the installed version with 'ainfra doctor environment'."
	switch {
	case from == "":
		list.add(findingEngine, name, ActionReview, next, "the template now uses %s", name)
	case to == "":
		list.add(findingEngine, name, ActionReview,
			"Remove inputs for this engine that the deployment no longer needs.",
			"the template no longer uses %s", name)
	default:
		list.add(findingEngine, name, ActionReview, next,
			"the supported versions of %s changed%s", name, change(rangePattern, from, to))
	}
}

func (list *findings) facts(locked, candidate facts) {
	if locked.resultVersion != "" && candidate.resultVersion != "" &&
		locked.resultVersion != candidate.resultVersion {
		list.add(findingResultVersion, "schema_version", ActionReview,
			"Check that every program that reads 'ainfra output' accepts the new format.",
			"the result format changes from version %s to %s", locked.resultVersion, candidate.resultVersion)
	}
	for _, engine := range []string{engineTofu, engineAnsible} {
		before, readable := locked.variables[engine]
		after, stillReadable := candidate.variables[engine]
		if !readable || !stillReadable {
			list.unreadableEngine(engine)
			continue
		}
		list.variables(engine, before, after)
	}
}

func (list *findings) unreadable(candidate facts) {
	for _, engine := range []string{engineTofu, engineAnsible} {
		if _, readable := candidate.variables[engine]; !readable {
			list.unreadableEngine(engine)
		}
	}
}

func (list *findings) unreadableEngine(engine string) {
	list.add(findingUnreadable, engine, ActionReview,
		"Compare docs/variables.md of both versions by hand.",
		"the variables of %s cannot be compared, because docs/variables.md does not have the standard form", engine)
}

func (list *findings) variables(engine string, before, after map[string]variable) {
	const set = "Set the variable in a native variable file of the deployment, unless it is already there."
	for name, row := range after {
		subject := engine + ":" + name
		old, known := before[name]
		if row.required && (!known || !old.required) {
			list.add(findingRequiredVariable, subject, ActionReview, set,
				"the variable %q of %s is now required", name, engine)
		}
		if !known {
			if !row.required {
				list.add(findingAddedVariable, subject, ActionNone, "",
					"the variable %q of %s is new and optional", name, engine)
			}
			continue
		}
		var changed []string
		for _, column := range comparedColumns {
			if old.cells[column] != row.cells[column] {
				changed = append(changed, column)
			}
		}
		if len(changed) > 0 {
			list.add(findingChangedVariable, subject, ActionReview,
				"Compare docs/variables.md of both versions with the value of the deployment.",
				"the documentation of the variable %q of %s changed: %s", name, engine, strings.Join(changed, ", "))
		}
	}
	for name := range before {
		if _, kept := after[name]; !kept {
			list.add(findingRemovedVariable, engine+":"+name, ActionReview,
				"Remove the variable from the native variable files of the deployment, if it is there.",
				"the variable %q of %s no longer exists", name, engine)
		}
	}
}

func (list *findings) deprecations(candidate facts) {
	for engine, variables := range candidate.variables {
		for name, row := range variables {
			if row.deprecation != "" {
				list.add(findingDeprecated, engine+":"+name, ActionReview,
					"Stop using the variable before it is removed.",
					"the variable %q of %s is %s", name, engine, row.deprecation)
			}
		}
	}
}

func sameElements(left, right []string) bool {
	return maps.Equal(elements(left), elements(right))
}

func elements(values []string) map[string]bool {
	result := map[string]bool{}
	for _, value := range values {
		result[value] = true
	}
	return result
}
