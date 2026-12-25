package catalog

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

const documentAPIVersion = "ainfra.projectious.work/v1"

// Source is the file from which a publisher builds a catalog.
type Source struct {
	APIVersion string        `yaml:"apiVersion"`
	Kind       string        `yaml:"kind"`
	Name       string        `yaml:"name"`
	Publisher  Publisher     `yaml:"publisher"`
	Sequence   int           `yaml:"sequence"`
	Templates  []SourceEntry `yaml:"templates"`
}

// SourceEntry selects one version. Everything else comes from its content.
type SourceEntry struct {
	Source       string        `yaml:"source"`
	Ref          string        `yaml:"ref"`
	Commit       string        `yaml:"commit"`
	Status       *Status       `yaml:"status"`
	Attestations []Attestation `yaml:"attestations"`
}

// ParseSource strictly decodes and validates a TemplateCatalogSource.
func ParseSource(contents []byte) (Source, error) {
	var document Source
	err := decodeYAML(contents, &document)
	if err == nil {
		err = document.validate()
	}
	if err != nil {
		return Source{}, Fail(CodeInvalid, "the source file is invalid: %s", err)
	}
	return document, nil
}

func (document Source) validate() error {
	if document.APIVersion != documentAPIVersion || document.Kind != "TemplateCatalogSource" {
		return errors.New("apiVersion or kind is not supported")
	}
	if err := validateHeader(document.Name, document.Publisher, document.Sequence, len(document.Templates)); err != nil {
		return err
	}
	for index, entry := range document.Templates {
		if entry.Attestations != nil && len(entry.Attestations) == 0 {
			return fmt.Errorf("template %d: attestations is empty", index+1)
		}
		if err := validateOrigin(entry.Source, entry.Ref, entry.Commit, entry.State(), entry.Attestations); err != nil {
			return fmt.Errorf("template %d: %w", index+1, err)
		}
	}
	return nil
}

// State returns the declared status. Without one, the version is active.
func (entry SourceEntry) State() Status {
	if entry.Status == nil {
		return Status{State: StateActive}
	}
	return *entry.Status
}

// Recorded returns the previous record of a revoked version, so that its
// revocation stays published even when its repository is gone.
func (entry SourceEntry) Recorded(previous *Document) (Entry, bool) {
	if previous == nil || entry.State().State != StateRevoked {
		return Entry{}, false
	}
	index := slices.IndexFunc(previous.Templates, func(other Entry) bool {
		return other.Source == entry.Source && other.Ref == entry.Ref && other.Commit == entry.Commit
	})
	if index < 0 {
		return Entry{}, false
	}
	return previous.Templates[index], true
}

// Continues refuses a source file that cannot follow the previous catalog.
// It runs before anything is fetched.
func (document Source) Continues(previous *Document) error {
	switch {
	case previous == nil && document.Sequence != 1:
		return Fail(CodeConflict, "sequence %d needs the previous catalog; name it with --previous", document.Sequence)
	case previous == nil:
		return nil
	case previous.Name != document.Name:
		return Fail(CodeConflict, "the previous catalog has the name %q", previous.Name)
	case previous.Sequence >= document.Sequence:
		return Fail(CodeConflict, "sequence must be greater than %d", previous.Sequence)
	}
	return nil
}

// Follows refuses a catalog that withdraws or changes a published version.
func (document Document) Follows(previous *Document) error {
	if previous == nil {
		return nil
	}
	for _, old := range previous.Templates {
		index := slices.IndexFunc(document.Templates, func(entry Entry) bool {
			return entry.Name == old.Name && entry.Version == old.Version
		})
		switch {
		case index < 0:
			return Fail(CodeConflict, "%s %s was published and is missing; revoke it instead", old.Name, old.Version)
		case document.Templates[index].Commit != old.Commit || document.Templates[index].Digest != old.Digest:
			return Fail(CodeConflict, "the content of %s %s differs from the published one", old.Name, old.Version)
		case old.Status.State == StateRevoked && document.Templates[index].Status.State != StateRevoked:
			return Fail(CodeConflict, "%s %s is revoked and must stay revoked", old.Name, old.Version)
		}
	}
	return nil
}

// Build combines the source file with the facts of its templates.
func (document Source) Build(entries []Entry, now time.Time) Document {
	return Document{APIVersion: apiVersion, Name: document.Name, Publisher: document.Publisher,
		Sequence: document.Sequence, IssuedAt: now.UTC().Format(timeLayout), Templates: entries}
}
