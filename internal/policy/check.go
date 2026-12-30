// Package policy asks programs of the operator to decide about an operation
// and enforces their decision. It has no policy language of its own.
package policy

import (
	"bytes"
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// The gates at which ainfra asks the configured checks.
const (
	GatePlan    = "plan"
	GateApply   = "apply"
	GateDestroy = "destroy"
)

const (
	defaultTimeout  = 30 * time.Second
	maximumChecks   = 16
	maximumEntries  = 64
	maximumArgument = 4096
)

var (
	namePattern    = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	timeoutPattern = regexp.MustCompile(`^(([1-9][0-9]?|[1-5][0-9]{2}|600)s|([1-9]|10)m)$`)
)

// Check is one validated policy check of the operator.
type Check struct {
	Name       string
	Executable string
	Arguments  []string
	Files      []string
	Gates      []string
	Timeout    time.Duration
}

// Checks holds the checks of all accepted configuration files. Sources lists
// the files that contain checks. Failure keeps an invalid setting, so that a
// command can report it like its other results. No gate passes with it.
type Checks struct {
	Failure     error
	Definitions map[string]Check
	Sources     []string
}

type definition struct {
	Executable string   `yaml:"executable"`
	Arguments  []string `yaml:"arguments"`
	Files      []string `yaml:"files"`
	Gates      []string `yaml:"gates"`
	Timeout    *string  `yaml:"timeout"`
}

// Parse strictly validates the setting policyChecks.
func Parse(node *yaml.Node) (map[string]Check, error) {
	if node.Kind != yaml.MappingNode || len(node.Content) == 0 {
		return nil, fail(CodeInvalid, "policyChecks must contain at least one check")
	}
	contents, err := yaml.Marshal(node)
	if err != nil {
		return nil, fail(CodeInvalid, "policyChecks cannot be read")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	var definitions map[string]definition
	if err := decoder.Decode(&definitions); err != nil {
		return nil, fail(CodeInvalid, "policyChecks: %s", err)
	}
	if len(definitions) > maximumChecks {
		return nil, fail(CodeInvalid, "policyChecks must contain at most %d checks", maximumChecks)
	}
	checks := make(map[string]Check, len(definitions))
	for _, name := range slices.Sorted(maps.Keys(definitions)) {
		check, err := definitions[name].check(name)
		if err != nil {
			return nil, fail(CodeInvalid, "policy check %q: %s", name, err)
		}
		checks[name] = check
	}
	return checks, nil
}

func (value definition) check(name string) (Check, error) {
	if !namePattern.MatchString(name) {
		return Check{}, errors.New("the name is invalid")
	}
	if !absolute(value.Executable) {
		return Check{}, errors.New("executable must be an absolute path")
	}
	if len(value.Arguments) > maximumEntries || slices.ContainsFunc(value.Arguments, func(argument string) bool {
		return utf8.RuneCountInString(argument) > maximumArgument || strings.ContainsRune(argument, 0)
	}) {
		return Check{}, errors.New("arguments has too many or invalid entries")
	}
	if len(value.Files) > maximumEntries || hasDuplicate(value.Files) ||
		slices.ContainsFunc(value.Files, func(path string) bool { return !absolute(path) }) {
		return Check{}, errors.New("files must contain different absolute paths")
	}
	if len(value.Gates) == 0 || hasDuplicate(value.Gates) || slices.ContainsFunc(value.Gates, func(gate string) bool {
		return gate != GatePlan && gate != GateApply && gate != GateDestroy
	}) {
		return Check{}, errors.New("gates must name plan, apply, or destroy, each at most once")
	}
	timeout := defaultTimeout
	if value.Timeout != nil {
		var err error
		if timeout, err = time.ParseDuration(*value.Timeout); err != nil ||
			!timeoutPattern.MatchString(*value.Timeout) {
			return Check{}, errors.New("timeout must be a time such as 30s, at most 10m")
		}
	}
	return Check{Name: name, Executable: value.Executable, Arguments: value.Arguments, Files: value.Files,
		Gates: value.Gates, Timeout: timeout}, nil
}

func absolute(path string) bool {
	return len(path) > 1 && filepath.IsAbs(path) && !strings.ContainsRune(path, 0)
}

func hasDuplicate(values []string) bool {
	sorted := slices.Sorted(slices.Values(values))
	return len(slices.Compact(sorted)) != len(values)
}

// Add combines the checks of a further file. It never changes a check.
func (checks *Checks) Add(definitions map[string]Check, source string) error {
	combined := maps.Clone(checks.Definitions)
	if combined == nil {
		combined = make(map[string]Check, len(definitions))
	}
	for _, name := range slices.Sorted(maps.Keys(definitions)) {
		if existing, exists := combined[name]; exists && !equal(existing, definitions[name]) {
			return fail(CodeInvalid, "policy check %q is already defined differently in another configuration file", name)
		}
		combined[name] = definitions[name]
	}
	if len(combined) > maximumChecks {
		return fail(CodeInvalid, "policyChecks must contain at most %d checks", maximumChecks)
	}
	checks.Definitions = combined
	if !slices.Contains(checks.Sources, source) {
		checks.Sources = append(slices.Clone(checks.Sources), source)
	}
	return nil
}

// equal ignores the order of gates and files and the difference between an absent and
// an empty list, because both have no effect.
func equal(left, right Check) bool {
	normalize := func(check Check) Check {
		check.Gates = slices.Sorted(slices.Values(check.Gates))
		check.Arguments = append([]string{}, check.Arguments...)
		check.Files = append([]string{}, slices.Sorted(slices.Values(check.Files))...)
		return check
	}
	return reflect.DeepEqual(normalize(left), normalize(right))
}

// At returns the checks of one gate in byte order of their names.
func (checks Checks) At(gate string) []Check {
	var selected []Check
	for _, name := range slices.Sorted(maps.Keys(checks.Definitions)) {
		if slices.Contains(checks.Definitions[name].Gates, gate) {
			selected = append(selected, checks.Definitions[name])
		}
	}
	return selected
}

// String names the checks with their gates for the environment doctor.
func (checks Checks) String() string {
	names := slices.Sorted(maps.Keys(checks.Definitions))
	for index, name := range names {
		gates := slices.DeleteFunc([]string{GatePlan, GateApply, GateDestroy}, func(gate string) bool {
			return !slices.Contains(checks.Definitions[name].Gates, gate)
		})
		names[index] = name + " (" + strings.Join(gates, ", ") + ")"
	}
	return strings.Join(names, "; ")
}

func seconds(duration time.Duration) string {
	return strconv.Itoa(int(duration.Seconds())) + " seconds"
}
