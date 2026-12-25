// Package credential acquires deployment credentials just in time, delivers
// them to exactly one lifecycle phase, and removes them afterwards. It
// implements deployment-credentials@v2.
package credential

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	documentfile "github.com/projectious-work/ainfra/internal/document"
	"go.yaml.in/yaml/v3"
)

// Lifecycle phases a slot can name.
const (
	PhaseInit      = "init"
	PhasePlan      = "plan"
	PhaseApply     = "apply"
	PhaseOutput    = "output"
	PhaseDestroy   = "destroy"
	PhaseConfigure = "configure"
)

// Credential providers.
const (
	ProviderEnvironment         = "environment"
	ProviderSOPS                = "sops"
	ProviderOpenBao             = "openbao"
	ProviderVault               = "vault"
	ProviderGoogleSecretManager = "google-secret-manager"
)

const (
	engineTofu    = "tofu"
	engineAnsible = "ansible"
	engineKV      = "kv-v2"
	engineDynamic = "dynamic"
	authTokenFile = "token-file"
	authJWT       = "jwt"

	maximumSlots           = 32
	defaultMinimumLifetime = 15 * time.Minute
	leastMinimumLifetime   = 2 * time.Minute
)

var (
	symbolPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	variablePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	mountPattern    = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	addressPattern  = regexp.MustCompile(`^https?://[^/?#@\s]+$`)
	durationPattern = regexp.MustCompile(`^[1-9][0-9]*[smh]$`)
)

// Delivery names the one variable that carries the value or the path of the
// private file with the value.
type Delivery struct {
	Environment string `json:"environment,omitempty" yaml:"environment"`
	File        string `json:"file,omitempty" yaml:"file"`
}

func (delivery Delivery) variable() string {
	if delivery.File != "" {
		return delivery.File
	}
	return delivery.Environment
}

// Slot is one credential need that a template declares.
type Slot struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Engine      string   `yaml:"engine"`
	Phases      []string `yaml:"phases"`
	Delivery    Delivery `yaml:"delivery"`
}

func (slot Slot) in(phase string) bool { return slices.Contains(slot.Phases, phase) }

// Auth selects how ainfra authenticates to OpenBao.
type Auth struct {
	Method    string `yaml:"method"`
	TokenFile string `yaml:"tokenFile"`
	Mount     string `yaml:"mount"`
	Role      string `yaml:"role"`
	JWTFile   string `yaml:"jwtFile"`
}

// Profile is one operator-owned credential source. It never contains a secret.
type Profile struct {
	Provider        string
	Variable        string
	File            string
	Key             []any
	PassEnvironment []string
	Address         string
	Namespace       string
	CAFile          string
	Auth            Auth
	Engine          string
	Mount           string
	Path            string
	Field           string
	MinimumLifetime time.Duration
	AllowRotation   bool
	Google          GoogleSecret
}

// leased reports whether the source issues a new credential with a lease at
// every acquisition.
func (profile Profile) leased() bool {
	return profile.Engine == engineDynamic
}

// ParseSlots strictly decodes and validates spec.credentials of a template.
func ParseSlots(node *yaml.Node) ([]Slot, error) {
	if node == nil || node.IsZero() {
		return nil, nil
	}
	var slots []Slot
	if node.Kind != yaml.SequenceNode {
		return nil, fail(CodeContract, "spec.credentials must be a list")
	}
	if problems := documentfile.Fields(node, &slots); len(problems) > 0 {
		failures := make([]error, len(problems))
		for index, problem := range problems {
			message := problem.Message
			if problem.Unknown {
				// The name could be a secret in the wrong place.
				message = "a field is unknown"
			}
			failures[index] = fail(CodeContract, "spec.credentials: %s", message).at(problem.Node)
		}
		return nil, errors.Join(failures...)
	}
	if err := strict(node, &slots); err != nil {
		return nil, fail(CodeContract, "spec.credentials: %s", err)
	}
	if len(slots) > maximumSlots {
		return nil, fail(CodeContract, "spec.credentials has more than %d slots", maximumSlots)
	}
	names, destinations := map[string]bool{}, map[string]bool{}
	for index, slot := range slots {
		if !symbolPattern.MatchString(slot.Name) {
			return nil, fail(CodeContract, "credential slot %d has an invalid name", index).at(entry(node.Content[index], "name"))
		}
		if names[slot.Name] {
			return nil, fail(CodeContract, "credential slot %q is declared twice", slot.Name).at(entry(node.Content[index], "name"))
		}
		names[slot.Name] = true
		if field, err := validateSlot(slot, mapping(node.Content[index])); err != nil {
			return nil, fail(CodeContract, "credential slot %q: %s", slot.Name, err).at(entry(node.Content[index], field...))
		}
		destination := slot.Engine + "\x00" + slot.Delivery.variable()
		if destinations[destination] {
			return nil, fail(CodeContract, "credential slot %q uses a destination that is already taken", slot.Name).
				at(entry(node.Content[index], "delivery"))
		}
		destinations[destination] = true
	}
	return slots, nil
}

// entry returns the value of a field, the key of its nearest parent, or the
// slot itself.
func entry(slot *yaml.Node, field ...string) *yaml.Node {
	if found := documentfile.Find(slot, field...); found != nil {
		return found
	}
	return slot
}

// validateSlot returns the first problem and the field that has it.
func validateSlot(slot Slot, present map[string]bool) (field []string, err error) {
	allowed := []string{PhaseInit, PhasePlan, PhaseApply, PhaseOutput, PhaseDestroy}
	switch slot.Engine {
	case engineTofu:
	case engineAnsible:
		allowed = []string{PhaseConfigure}
	default:
		return []string{"engine"}, errors.New("engine must be tofu or ansible")
	}
	if len(slot.Phases) == 0 {
		return []string{"phases"}, errors.New("at least one phase is required")
	}
	seen := map[string]bool{}
	for index, phase := range slot.Phases {
		if !slices.Contains(allowed, phase) || seen[phase] {
			return []string{"phases", strconv.Itoa(index)}, fmt.Errorf("phases must be distinct phases of the engine %s", slot.Engine)
		}
		seen[phase] = true
	}
	if present["description"] && slot.Description == "" {
		return []string{"description"}, errors.New("description must not be empty")
	}
	if (slot.Delivery.Environment == "") == (slot.Delivery.File == "") {
		return []string{"delivery"}, errors.New("exactly one delivery is required")
	}
	name, delivery := slot.Delivery.variable(), "environment"
	if slot.Delivery.File != "" {
		delivery = "file"
	}
	if !variablePattern.MatchString(name) {
		return []string{"delivery", delivery}, errors.New("the delivery is not a valid variable name")
	}
	if reserved(name) {
		return []string{"delivery", delivery}, fmt.Errorf("the destination %s is reserved", name)
	}
	return nil, nil
}

// reserved reports destinations that could change how a child process works.
func reserved(name string) bool {
	upper := strings.ToUpper(name)
	switch upper {
	case "TF_HTTP_USERNAME", "TF_HTTP_PASSWORD":
		return false
	case "HOME", "PATH", "SHELL", "ENV", "BASH_ENV", "IFS", "TMPDIR", "LANG",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_OPTIONS":
		return true
	}
	if strings.HasSuffix(upper, "_PROXY") {
		return true
	}
	if strings.HasPrefix(upper, "TF_TOKEN_") && len(upper) > len("TF_TOKEN_") {
		return false
	}
	for _, prefix := range []string{"LC_", "LD_", "DYLD_", "PYTHON", "PERL", "GIT_",
		"ANSIBLE_", "AINFRA_", "TF_"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	return false
}

// ParseBinding splits SLOT=PROFILE and checks both names.
func ParseBinding(value string) (slot, profile string, err error) {
	slot, profile, found := strings.Cut(value, "=")
	if !found || !symbolPattern.MatchString(slot) || !symbolPattern.MatchString(profile) {
		return "", "", errors.New("a binding has the form SLOT=PROFILE with names in lower case")
	}
	return slot, profile, nil
}

// ParseBindings strictly decodes spec.credentialBindings of a deployment.
func ParseBindings(node *yaml.Node) (map[string]string, error) {
	if node == nil || node.IsZero() {
		return map[string]string{}, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, fail(CodeContract, "spec.credentialBindings must be a mapping")
	}
	bindings := map[string]string{}
	for index := 0; index+1 < len(node.Content); index += 2 {
		slot, profile := node.Content[index], node.Content[index+1]
		if slot.Tag != "!!str" || !symbolPattern.MatchString(slot.Value) {
			return nil, fail(CodeContract, "spec.credentialBindings has an invalid slot name").at(slot)
		}
		if profile.Kind != yaml.ScalarNode || profile.Tag != "!!str" ||
			!symbolPattern.MatchString(profile.Value) {
			return nil, fail(CodeContract, "the binding of slot %q is not a profile name", slot.Value).at(profile)
		}
		if _, duplicate := bindings[slot.Value]; duplicate {
			return nil, fail(CodeContract, "slot %q is bound twice", slot.Value).at(slot)
		}
		bindings[slot.Value] = profile.Value
	}
	if len(bindings) > maximumSlots {
		return nil, fail(CodeContract, "spec.credentialBindings has more than %d entries", maximumSlots)
	}
	return bindings, nil
}

// ParseProfiles strictly decodes credentialProfiles of one configuration file.
func ParseProfiles(node *yaml.Node) (map[string]Profile, error) {
	if node == nil || node.IsZero() {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, fail(CodeProfile, "credentialProfiles must be a mapping")
	}
	profiles := map[string]Profile{}
	for index := 0; index+1 < len(node.Content); index += 2 {
		name := node.Content[index]
		if name.Tag != "!!str" || !symbolPattern.MatchString(name.Value) {
			return nil, fail(CodeProfile, "credentialProfiles has an invalid profile name")
		}
		if _, duplicate := profiles[name.Value]; duplicate {
			return nil, fail(CodeProfile, "credential profile %q is defined twice", name.Value)
		}
		profile, err := parseProfile(node.Content[index+1])
		if err != nil {
			return nil, fail(CodeProfile, "credential profile %q: %s", name.Value, err)
		}
		profiles[name.Value] = profile
	}
	return profiles, nil
}

func parseProfile(node *yaml.Node) (Profile, error) {
	if node.Kind != yaml.MappingNode {
		return Profile{}, errors.New("a mapping is required")
	}
	var selector struct {
		Provider string `yaml:"provider"`
	}
	if err := node.Decode(&selector); err != nil {
		return Profile{}, errors.New("provider is invalid")
	}
	switch selector.Provider {
	case ProviderEnvironment:
		return parseEnvironmentProfile(node)
	case ProviderSOPS:
		return parseSOPSProfile(node)
	case ProviderOpenBao, ProviderVault:
		return parseOpenBaoProfile(node)
	case ProviderGoogleSecretManager:
		return parseGoogleProfile(node)
	default:
		return Profile{}, errors.New("provider must be environment, sops, openbao, vault, or google-secret-manager")
	}
}

func parseEnvironmentProfile(node *yaml.Node) (Profile, error) {
	var value struct {
		Provider string `yaml:"provider"`
		Variable string `yaml:"variable"`
	}
	if err := strict(node, &value); err != nil {
		return Profile{}, err
	}
	if !variablePattern.MatchString(value.Variable) {
		return Profile{}, errors.New("variable is not a valid variable name")
	}
	return Profile{Provider: value.Provider, Variable: value.Variable}, nil
}

func parseSOPSProfile(node *yaml.Node) (Profile, error) {
	var value struct {
		Provider        string      `yaml:"provider"`
		File            string      `yaml:"file"`
		Key             []yaml.Node `yaml:"key"`
		PassEnvironment []string    `yaml:"passEnvironment"`
	}
	if err := strict(node, &value); err != nil {
		return Profile{}, err
	}
	if !absolute(value.File) {
		return Profile{}, errors.New("file must be an absolute path")
	}
	if len(value.Key) == 0 {
		return Profile{}, errors.New("key must name at least one element")
	}
	key := make([]any, len(value.Key))
	for index := range value.Key {
		element := &value.Key[index]
		var number int64
		switch {
		case element.Kind == yaml.ScalarNode && element.Tag == "!!str" && element.Value != "":
			key[index] = element.Value
		case element.Kind == yaml.ScalarNode && element.Tag == "!!int" &&
			element.Decode(&number) == nil && number >= 0:
			key[index] = number
		default:
			return Profile{}, errors.New("key must contain names and list positions")
		}
	}
	seen := map[string]bool{}
	for _, name := range value.PassEnvironment {
		if !variablePattern.MatchString(name) || seen[name] {
			return Profile{}, errors.New("passEnvironment must contain distinct variable names")
		}
		seen[name] = true
	}
	return Profile{Provider: value.Provider, File: value.File, Key: key,
		PassEnvironment: value.PassEnvironment}, nil
}

func parseOpenBaoProfile(node *yaml.Node) (Profile, error) {
	var value struct {
		Provider        string    `yaml:"provider"`
		Address         string    `yaml:"address"`
		Namespace       string    `yaml:"namespace"`
		CAFile          string    `yaml:"caFile"`
		Auth            yaml.Node `yaml:"auth"`
		Engine          string    `yaml:"engine"`
		Mount           string    `yaml:"mount"`
		Path            string    `yaml:"path"`
		Field           string    `yaml:"field"`
		MinimumLifetime string    `yaml:"minimumLifetime"`
		AllowRotation   bool      `yaml:"allowRotation"`
	}
	if err := strict(node, &value); err != nil {
		return Profile{}, err
	}
	present := mapping(node)
	profile := Profile{Provider: value.Provider, Address: value.Address,
		Namespace: value.Namespace, CAFile: value.CAFile, Engine: value.Engine,
		Mount: value.Mount, Path: value.Path, Field: value.Field,
		AllowRotation: value.AllowRotation}
	if err := checkAddress("address", value.Address); err != nil {
		return Profile{}, err
	}
	if present["namespace"] && value.Namespace == "" {
		return Profile{}, errors.New("namespace must not be empty")
	}
	if present["caFile"] && !absolute(value.CAFile) {
		return Profile{}, errors.New("caFile must be an absolute path")
	}
	auth, err := parseAuth(&value.Auth)
	if err != nil {
		return Profile{}, err
	}
	profile.Auth = auth
	if !safeURLPath(value.Mount) || !safeURLPath(value.Path) {
		return Profile{}, errors.New("mount and path must be relative and normalized")
	}
	if value.Field == "" {
		return Profile{}, errors.New("field is required")
	}
	switch value.Engine {
	case engineKV:
		if present["minimumLifetime"] {
			return Profile{}, errors.New("minimumLifetime applies only to the engine dynamic")
		}
	case engineDynamic:
		if present["allowRotation"] {
			return Profile{}, errors.New("allowRotation applies only to the engine kv-v2")
		}
		profile.MinimumLifetime = defaultMinimumLifetime
		if present["minimumLifetime"] {
			if profile.MinimumLifetime, err = parseMinimumLifetime(value.MinimumLifetime); err != nil {
				return Profile{}, err
			}
		}
	default:
		return Profile{}, errors.New("engine must be kv-v2 or dynamic")
	}
	return profile, nil
}

// checkAddress accepts a URL with host and port. Plain HTTP stays on the
// machine.
func checkAddress(field, value string) error {
	address, err := url.Parse(value)
	if err != nil || !addressPattern.MatchString(value) || address.Hostname() == "" {
		return fmt.Errorf("%s must be a URL with host and port only", field)
	}
	if address.Scheme == "http" && !loopback(address.Hostname()) {
		return fmt.Errorf("%s must use https, because the host is remote", field)
	}
	return nil
}

func parseMinimumLifetime(value string) (time.Duration, error) {
	if !durationPattern.MatchString(value) {
		return 0, errors.New("minimumLifetime must be a number with the unit s, m, or h")
	}
	lifetime, err := time.ParseDuration(value)
	if err != nil || lifetime < leastMinimumLifetime {
		return 0, errors.New("minimumLifetime must be at least 2m")
	}
	return lifetime, nil
}

func parseAuth(node *yaml.Node) (Auth, error) {
	if node.Kind != yaml.MappingNode {
		return Auth{}, errors.New("auth is required")
	}
	var auth Auth
	if err := strict(node, &auth); err != nil {
		return Auth{}, err
	}
	present := mapping(node)
	switch auth.Method {
	case authTokenFile:
		if present["mount"] || present["role"] || present["jwtFile"] || !absolute(auth.TokenFile) {
			return Auth{}, errors.New("auth token-file requires only an absolute tokenFile")
		}
	case authJWT:
		if !present["mount"] {
			auth.Mount = "jwt"
		}
		if present["tokenFile"] || auth.Role == "" || !absolute(auth.JWTFile) || !safeURLPath(auth.Mount) {
			return Auth{}, errors.New("auth jwt requires a role, an absolute jwtFile, and a valid mount")
		}
	default:
		return Auth{}, errors.New("auth.method must be token-file or jwt")
	}
	return auth, nil
}

// strict decodes one node and refuses unknown fields, duplicates, and nulls.
func strict(node *yaml.Node, target any) error {
	if hasNull(node) {
		return errors.New("a field has no value")
	}
	contents, err := yaml.Marshal(node)
	if err != nil {
		return errors.New("the document cannot be read")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(contents))
	decoder.KnownFields(true)
	if err := decoder.Decode(target); err != nil && !errors.Is(err, io.EOF) {
		// The decoder quotes scalar values, which could be a secret that was
		// put into the wrong place.
		return errors.New("a field is unknown, repeated, or has the wrong type")
	}
	return nil
}

func hasNull(node *yaml.Node) bool {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return true
	}
	return slices.ContainsFunc(node.Content, hasNull)
}

func mapping(node *yaml.Node) map[string]bool {
	present := map[string]bool{}
	for index := 0; index+1 < len(node.Content); index += 2 {
		present[node.Content[index].Value] = true
	}
	return present
}

func absolute(path string) bool {
	return len(path) > 1 && strings.HasPrefix(path, "/") && !strings.ContainsAny(path, "\n\x00")
}

func safeURLPath(path string) bool {
	if !mountPattern.MatchString(path) {
		return false
	}
	for segment := range strings.SplitSeq(path, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	address := net.ParseIP(host)
	return address != nil && address.IsLoopback()
}

// PlanPhases returns the phases whose slots a plan of the intent needs.
func PlanPhases(destroy, hasInventory bool) []string {
	if destroy {
		return []string{PhaseInit, PhasePlan, PhaseDestroy}
	}
	phases := []string{PhaseInit, PhasePlan, PhaseApply, PhaseOutput}
	if hasInventory {
		phases = append(phases, PhaseConfigure)
	}
	return phases
}

// minimumValue is the least length of a credential in bytes.
const minimumValue = 8

// checkValue applies the value rules and returns the text to deliver.
func checkValue(value string, delivery Delivery) (string, error) {
	if strings.ContainsRune(value, 0) {
		return "", errors.New("the value contains a NUL byte")
	}
	if delivery.Environment != "" {
		if trimmed, found := strings.CutSuffix(value, "\n"); found {
			value = strings.TrimSuffix(trimmed, "\r")
		}
		if strings.ContainsAny(value, "\r\n") {
			return "", errors.New("the value contains a line break and cannot be delivered in a variable")
		}
	}
	if len(value) < minimumValue || len(value) > 64<<10 {
		return "", errors.New("the value must have between 8 bytes and 64 KiB")
	}
	return value, nil
}

func sortedUnion(groups ...[]string) []string {
	seen, union := map[string]bool{}, []string{}
	for _, group := range groups {
		for _, value := range group {
			if !seen[value] {
				seen[value] = true
				union = append(union, value)
			}
		}
	}
	sort.Strings(union)
	return union
}
