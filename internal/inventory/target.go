package inventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
)

// Schema versions of the standardized output.
const (
	SchemaVersion1 = "1"
	SchemaVersion2 = "2"
)

const (
	protocolSSH        = "ssh"
	protocolKubernetes = "kubernetes"
)

var (
	symbolPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	addressPattern  = regexp.MustCompile(`^[A-Za-z0-9:][A-Za-z0-9.:-]{0,252}$`)
	providerPattern = regexp.MustCompile(`^https://(?:[A-Za-z0-9][A-Za-z0-9.-]*|\[[0-9A-Fa-f:]+\])(?::[1-9][0-9]{0,4})?$`)
)

// protocolRule is one row of the table in THO-012.
type protocolRule struct {
	capabilities, credentials, trust []string
}

var protocolRules = map[string]protocolRule{
	protocolSSH: {capabilities: []string{"ssh", "docker", "podman"},
		credentials: []string{"ssh-key", "ssh-certificate"}, trust: []string{"ssh-known-hosts", "ssh-ca"}},
	protocolKubernetes: {capabilities: []string{"kubernetes"},
		credentials: []string{"kubeconfig", "bearer-token", "client-certificate"}, trust: []string{"x509-ca"}},
}

// Target is one place where a workload tool can deploy. It names credentials
// and trust anchors but never contains them.
type Target struct {
	Capabilities []string   `json:"capabilities"`
	Platforms    []Platform `json:"platforms"`
	Endpoints    []Endpoint `json:"endpoints"`
	References   References `json:"references"`
}

// Platform is one operating system and processor architecture of a target.
type Platform struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

// Endpoint is one access path of a target.
type Endpoint struct {
	Protocol   string `json:"protocol"`
	Network    string `json:"network"`
	Address    string `json:"address"`
	Port       int    `json:"port"`
	User       string `json:"user,omitempty"`
	Credential string `json:"credential"`
	Trust      string `json:"trust"`
}

// References describes every name that the endpoints of a target use.
type References struct {
	Credentials map[string]CredentialReference `json:"credentials"`
	Trust       map[string]TrustReference      `json:"trust"`
	Providers   map[string]ProviderReference   `json:"providers,omitempty"`
}

// CredentialReference is a symbolic credential.
type CredentialReference struct {
	Type     string `json:"type"`
	Provider string `json:"provider,omitempty"`
}

// TrustReference is a symbolic trust anchor.
type TrustReference struct {
	Type string `json:"type"`
}

// ProviderReference tells where a consumer can obtain a credential.
type ProviderReference struct {
	Type    string   `json:"type"`
	Address string   `json:"address"`
	Auth    []string `json:"auth"`
}

// DecodeClosed decodes exactly one JSON value into target. It refuses unknown
// and duplicate members, missing required members, and values that a Go struct
// would silently change, such as null.
func DecodeClosed(contents []byte, target any) error {
	if err := refuseDuplicates(contents); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	encoded, err := json.Marshal(target)
	if err != nil {
		return err
	}
	var original, decoded any
	if err := errors.Join(json.Unmarshal(contents, &original), json.Unmarshal(encoded, &decoded)); err != nil {
		return err
	}
	if !reflect.DeepEqual(original, decoded) {
		return errors.New("a required member is missing or a member has an unsupported value")
	}
	return nil
}

// refuseDuplicates also refuses anything after the first JSON value.
func refuseDuplicates(contents []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.UseNumber()
	if err := scanValue(decoder, 0); err != nil {
		return err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return errors.New("the document must contain exactly one JSON value")
	}
	return nil
}

// maximumDepth is far above every document of ainfra. Untrusted documents must
// not exhaust the stack.
const maximumDepth = 100

func scanValue(decoder *json.Decoder, depth int) error {
	if depth > maximumDepth {
		return errors.New("the document is nested too deeply")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if token == nil {
		return errors.New("a member has no value")
	}
	delimiter, nested := token.(json.Delim)
	if !nested {
		return nil
	}
	seen := map[string]bool{}
	for decoder.More() {
		if delimiter == '{' {
			name, err := decoder.Token()
			if err != nil {
				return err
			}
			text, _ := name.(string)
			if seen[text] {
				return fmt.Errorf("the member %q occurs twice", text)
			}
			seen[text] = true
		}
		if err := scanValue(decoder, depth+1); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}

// ValidateTargets enforces the closed contract of the targets of version 2.
func ValidateTargets(targets map[string]Target) error {
	if len(targets) == 0 || len(targets) > 100 {
		return errors.New("standard output version 2 must contain 1 to 100 targets")
	}
	for name, target := range targets {
		if !symbolPattern.MatchString(name) {
			return fmt.Errorf("invalid target name %q", name)
		}
		for _, text := range append(target.texts(), name) {
			if secretPattern.MatchString(text) {
				return fmt.Errorf("target %q contains secret-shaped material", name)
			}
		}
		if err := target.validate(); err != nil {
			return fmt.Errorf("target %q: %w", name, err)
		}
	}
	return nil
}

func (target Target) validate() error {
	var known []string
	for _, rule := range protocolRules {
		known = append(known, rule.capabilities...)
	}
	if !distinctSubset(target.Capabilities, known) {
		return errors.New("capabilities must be distinct supported values")
	}
	if len(target.Platforms) == 0 || len(target.Platforms) > 4 || hasDuplicates(target.Platforms) {
		return errors.New("1 to 4 distinct platforms are required")
	}
	for _, platform := range target.Platforms {
		if platform.OS != "linux" || platform.Architecture != "amd64" && platform.Architecture != "arm64" {
			return errors.New("the platform is not supported")
		}
	}
	if len(target.Endpoints) == 0 || len(target.Endpoints) > 16 || hasDuplicates(target.Endpoints) {
		return errors.New("1 to 16 distinct endpoints are required")
	}
	protocols, used := map[string]bool{}, usedReferences{map[string]bool{}, map[string]bool{}, map[string]bool{}}
	for index, endpoint := range target.Endpoints {
		if err := target.validateEndpoint(endpoint, used); err != nil {
			return fmt.Errorf("endpoint %d: %w", index, err)
		}
		protocols[endpoint.Protocol] = true
	}
	for protocol, rule := range protocolRules {
		offered := slices.ContainsFunc(target.Capabilities, func(capability string) bool {
			return slices.Contains(rule.capabilities, capability)
		})
		if offered != protocols[protocol] {
			return fmt.Errorf("the protocol %s and its capabilities must be declared together", protocol)
		}
	}
	return target.References.validate(used)
}

type usedReferences struct{ credentials, trust, providers map[string]bool }

func (target Target) validateEndpoint(endpoint Endpoint, used usedReferences) error {
	rule, known := protocolRules[endpoint.Protocol]
	if !known {
		return errors.New("the protocol is not supported")
	}
	if endpoint.Network != "public" && endpoint.Network != "private" {
		return errors.New("network must be public or private")
	}
	if !addressPattern.MatchString(endpoint.Address) || endpoint.Port < 1 || endpoint.Port > 65535 {
		return errors.New("address or port is invalid")
	}
	if endpoint.Protocol == protocolSSH && !userPattern.MatchString(endpoint.User) ||
		endpoint.Protocol != protocolSSH && endpoint.User != "" {
		return errors.New("a user is required for ssh and not allowed otherwise")
	}
	credential, found := target.References.Credentials[endpoint.Credential]
	if !found || !slices.Contains(rule.credentials, credential.Type) {
		return errors.New("the credential reference is unknown or has the wrong type")
	}
	trust, found := target.References.Trust[endpoint.Trust]
	if !found || !slices.Contains(rule.trust, trust.Type) {
		return errors.New("the trust reference is unknown or has the wrong type")
	}
	used.credentials[endpoint.Credential], used.trust[endpoint.Trust] = true, true
	return nil
}

func (references References) validate(used usedReferences) error {
	for name, credential := range references.Credentials {
		if !symbolPattern.MatchString(name) || !used.credentials[name] {
			return errors.New("a credential reference has an invalid name or is not used")
		}
		if credential.Provider == "" {
			continue
		}
		if _, found := references.Providers[credential.Provider]; !found {
			return errors.New("a credential refers to an unknown provider")
		}
		used.providers[credential.Provider] = true
	}
	for name := range references.Trust {
		if !symbolPattern.MatchString(name) || !used.trust[name] {
			return errors.New("a trust reference has an invalid name or is not used")
		}
	}
	if len(references.Providers) > 8 {
		return errors.New("a target can have at most 8 providers")
	}
	for name, provider := range references.Providers {
		if !symbolPattern.MatchString(name) || !used.providers[name] {
			return errors.New("a provider reference has an invalid name or is not used")
		}
		if provider.Type != "openbao" || len(provider.Address) > 300 ||
			!providerPattern.MatchString(provider.Address) ||
			!distinctSubset(provider.Auth, []string{"jwt", "token"}) {
			return errors.New("a provider reference is invalid")
		}
	}
	return nil
}

// texts returns every name and text of the target that a template controls.
func (target Target) texts() []string {
	texts := slices.Clone(target.Capabilities)
	for _, platform := range target.Platforms {
		texts = append(texts, platform.OS, platform.Architecture)
	}
	for _, endpoint := range target.Endpoints {
		texts = append(texts, endpoint.Protocol, endpoint.Network, endpoint.Address, endpoint.User,
			endpoint.Credential, endpoint.Trust)
	}
	for name, credential := range target.References.Credentials {
		texts = append(texts, name, credential.Type, credential.Provider)
	}
	for name, trust := range target.References.Trust {
		texts = append(texts, name, trust.Type)
	}
	for name, provider := range target.References.Providers {
		texts = append(texts, name, provider.Type, provider.Address)
		texts = append(texts, provider.Auth...)
	}
	return texts
}

func distinctSubset(values, allowed []string) bool {
	return len(values) > 0 && !hasDuplicates(values) &&
		!slices.ContainsFunc(values, func(value string) bool { return !slices.Contains(allowed, value) })
}

func hasDuplicates[T comparable](values []T) bool {
	seen := make(map[T]bool, len(values))
	for _, value := range values {
		if seen[value] {
			return true
		}
		seen[value] = true
	}
	return false
}
