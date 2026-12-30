package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/projectious-work/ainfra/internal/inventory"
	"github.com/projectious-work/ainfra/internal/signature"
	"github.com/projectious-work/ainfra/internal/source"
)

// Files of a catalog directory.
const (
	DocumentFile = "catalog.json"
	EnvelopeFile = "catalog.dsse.json"
)

// PayloadType is signed with every catalog.
const PayloadType = "application/vnd.projectious.ainfra.catalog.v1+json"

// States of an entry.
const (
	StateActive     = "active"
	StateDeprecated = "deprecated"
	StateRevoked    = "revoked"
)

const (
	apiVersion       = "ainfra.catalog/v1"
	timeLayout       = "2006-01-02T15:04:05Z"
	maximumEntries   = 10000
	maximumSequence  = 1<<31 - 1
	maximumLocation  = 2048
	maximumAttesting = 32
)

var (
	namePattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	templatePattern  = regexp.MustCompile(`^[a-z][a-z0-9-]{2,62}$`)
	versionPattern   = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)
	refPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]{0,254}$`)
	commitPattern    = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	digestPattern    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	inventoryPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,199}$`)
	httpsPattern     = regexp.MustCompile(`^https://[^\s@?#/]+(?:/[^\s?#]*)?$`)
	sourcePattern    = regexp.MustCompile(`^git::(?:https://[^\s@?#/]+|ssh://(?:[^\s:@?#/]+@)?[^\s@?#/]+)/[^\s?#]+$`)
)

// Document is catalog.json.
type Document struct {
	APIVersion string    `json:"apiVersion"`
	Name       string    `json:"name"`
	Publisher  Publisher `json:"publisher"`
	Sequence   int       `json:"sequence"`
	IssuedAt   string    `json:"issuedAt"`
	Templates  []Entry   `json:"templates"`
}

// Publisher is what the publisher says about itself. Only a signature proves
// who published a catalog.
type Publisher struct {
	Name string `json:"name" yaml:"name"`
	URL  string `json:"url,omitempty" yaml:"url"`
}

// Entry is one template version.
type Entry struct {
	Name         string        `json:"name"`
	Version      string        `json:"version"`
	Description  string        `json:"description,omitempty"`
	Source       string        `json:"source"`
	Ref          string        `json:"ref"`
	Commit       string        `json:"commit"`
	Digest       string        `json:"digest"`
	Contract     string        `json:"contract"`
	Engines      Engines       `json:"engines"`
	Inventory    string        `json:"inventory"`
	Status       Status        `json:"status"`
	Attestations []Attestation `json:"attestations,omitempty"`
}

// Engines holds the version ranges of the template manifest.
type Engines struct {
	OpenTofu string `json:"opentofu"`
	Ansible  string `json:"ansible,omitempty"`
}

// Status is the current judgement of the publisher about one version.
type Status struct {
	State       string `json:"state" yaml:"state"`
	Reason      string `json:"reason,omitempty" yaml:"reason"`
	Since       string `json:"since,omitempty" yaml:"since"`
	Replacement string `json:"replacement,omitempty" yaml:"replacement"`
}

// Attestation references a statement that ainfra neither fetches nor checks.
type Attestation struct {
	Type   string `json:"type" yaml:"type"`
	URI    string `json:"uri" yaml:"uri"`
	Digest string `json:"digest" yaml:"digest"`
}

// Files holds the exact bytes of a catalog. Envelope is nil when the catalog
// is not signed.
type Files struct{ Document, Envelope []byte }

// Hash returns the digest of exact bytes.
func Hash(contents []byte) string {
	digest := sha256.Sum256(contents)
	return "sha256:" + hex.EncodeToString(digest[:])
}

// Encode validates a catalog and returns its bytes.
func Encode(document Document) ([]byte, error) {
	if err := document.validate(); err != nil {
		return nil, Fail(CodeInvalid, "the catalog is invalid: %s", err)
	}
	contents, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(contents, '\n'), nil
}

// Read decodes a catalog. It does not decide about trust.
func (files Files) Read() (Document, *signature.Envelope, error) {
	var document Document
	err := inventory.DecodeClosed(files.Document, &document)
	if err == nil {
		err = document.validate()
	}
	if err != nil {
		return Document{}, nil, Fail(CodeInvalid, "%s is invalid: %s", DocumentFile, err)
	}
	if files.Envelope == nil {
		return document, nil, nil
	}
	envelope, err := signature.Read(files.Envelope, PayloadType)
	if err != nil {
		return Document{}, nil, Fail(CodeInvalid, "%s is invalid: %s", EnvelopeFile, err)
	}
	return document, envelope, nil
}

func (document Document) validate() error {
	if document.APIVersion != apiVersion {
		return errors.New("apiVersion is not supported")
	}
	if !validTime(document.IssuedAt) {
		return errors.New("issuedAt is not a UTC time")
	}
	if err := validateHeader(document.Name, document.Publisher, document.Sequence, len(document.Templates)); err != nil {
		return err
	}
	versions, digests := map[[2]string]Status{}, map[string]struct{}{}
	for _, entry := range document.Templates {
		if err := entry.validate(); err != nil {
			return fmt.Errorf("template %.63q %.63q: %w", entry.Name, entry.Version, err)
		}
		key := [2]string{entry.Name, entry.Version}
		if _, repeated := versions[key]; repeated {
			return fmt.Errorf("%s %s occurs twice", entry.Name, entry.Version)
		}
		if _, repeated := digests[entry.Digest]; repeated {
			return fmt.Errorf("the content of %s %s occurs twice", entry.Name, entry.Version)
		}
		versions[key], digests[entry.Digest] = entry.Status, struct{}{}
	}
	for _, entry := range document.Templates {
		if entry.Status.Replacement == "" {
			continue
		}
		replacement, listed := versions[[2]string{entry.Name, entry.Status.Replacement}]
		if !listed || replacement.State == StateRevoked {
			return fmt.Errorf("the replacement of %s %s is missing or revoked", entry.Name, entry.Version)
		}
	}
	return nil
}

func validateHeader(name string, publisher Publisher, sequence, entries int) error {
	switch {
	case !namePattern.MatchString(name):
		return errors.New("the name of the catalog is invalid")
	case !validText(publisher.Name, 200) || publisher.URL != "" && !validLocation(publisher.URL, httpsPattern):
		return errors.New("the publisher is invalid")
	case sequence < 1 || sequence > maximumSequence:
		return errors.New("sequence must be a positive number")
	case entries < 1 || entries > maximumEntries:
		return fmt.Errorf("it must list 1 to %d templates", maximumEntries)
	}
	return nil
}

func (entry Entry) validate() error {
	if !templatePattern.MatchString(entry.Name) || !versionPattern.MatchString(entry.Version) ||
		entry.Description != "" && !validText(entry.Description, 500) ||
		!digestPattern.MatchString(entry.Digest) || !validText(entry.Contract, 200) ||
		!validText(entry.Engines.OpenTofu, 200) ||
		entry.Engines.Ansible != "" && !validText(entry.Engines.Ansible, 200) ||
		!inventoryPattern.MatchString(entry.Inventory) {
		return errors.New("a member has an unsupported value")
	}
	return validateOrigin(entry.Source, entry.Ref, entry.Commit, entry.Status, entry.Attestations)
}

func validateOrigin(location, ref, commit string, status Status, attestations []Attestation) error {
	if err := validateSource(location, ref); err != nil {
		return err
	}
	if !commitPattern.MatchString(commit) {
		return errors.New("commit is not a full Git commit")
	}
	if len(attestations) > maximumAttesting {
		return errors.New("it has too many attestations")
	}
	for _, attestation := range attestations {
		if !validLocation(attestation.Type, httpsPattern) || !validLocation(attestation.URI, httpsPattern) ||
			!digestPattern.MatchString(attestation.Digest) {
			return errors.New("an attestation is invalid")
		}
	}
	return status.validate()
}

func validateSource(location, ref string) error {
	reference, err := source.Parse(location, ref)
	if err != nil || reference.Kind != source.KindGit || !validLocation(location, sourcePattern) ||
		!refPattern.MatchString(ref) {
		return errors.New("source or ref is not a supported Git reference without credentials and query")
	}
	parsed, err := url.Parse(reference.Repository)
	if err != nil {
		return errors.New("the source has an invalid URL")
	}
	if _, password := parsed.User.Password(); password || parsed.Scheme == "https" && parsed.User != nil {
		return errors.New("the source must not contain credentials")
	}
	return nil
}

func (status Status) validate() error {
	switch status.State {
	case StateActive:
		if status != (Status{State: StateActive}) {
			return errors.New("an active version has only a state")
		}
		return nil
	case StateDeprecated, StateRevoked:
		if !validText(status.Reason, 500) || !validTime(status.Since) ||
			status.Replacement != "" && !versionPattern.MatchString(status.Replacement) {
			return errors.New("a deprecated or revoked version needs a reason and the time since")
		}
		return nil
	default:
		return errors.New("the state is not supported")
	}
}

func validLocation(value string, pattern *regexp.Regexp) bool {
	return len(value) <= maximumLocation && validText(value, maximumLocation) && pattern.MatchString(value)
}

// validText accepts one line without characters that control a terminal.
func validText(value string, limit int) bool {
	return value != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit &&
		!strings.ContainsFunc(value, func(char rune) bool {
			return unicode.IsControl(char) || char == '\u2028' || char == '\u2029'
		})
}

func validTime(value string) bool {
	_, err := time.Parse(timeLayout, value)
	return err == nil
}

// Types returns the distinct attestation types of the entry.
func (entry Entry) Types() []string {
	types := []string{}
	for _, attestation := range entry.Attestations {
		if !slices.Contains(types, attestation.Type) {
			types = append(types, attestation.Type)
		}
	}
	return types
}
