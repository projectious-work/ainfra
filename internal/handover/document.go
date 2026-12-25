package handover

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"time"

	"github.com/projectious-work/ainfra/internal/inventory"
	"github.com/projectious-work/ainfra/internal/signature"
)

// Files of a handover directory.
const (
	ResultFile     = "result.json"
	TargetFile     = "target.json"
	ProvenanceFile = "provenance.json"
	EnvelopeFile   = "provenance.dsse.json"
)

const (
	targetAPIVersion = "ainfra.target/v1"
	statementType    = "https://in-toto.io/Statement/v1"
	predicateType    = "https://schemas.projectious.work/ainfra/deployment-provenance/v1"
	timeLayout       = "2006-01-02T15:04:05Z"
)

// Named is a deployment name with the digest of its manifest.
type Named struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

// Document is target.json.
type Document struct {
	APIVersion string                      `json:"apiVersion"`
	URI        string                      `json:"uri"`
	Deployment Named                       `json:"deployment"`
	Run        DocumentRun                 `json:"run"`
	Result     DocumentResult              `json:"result"`
	Targets    map[string]inventory.Target `json:"targets"`
}

// DocumentRun identifies the run of a target description.
type DocumentRun struct {
	ID          string `json:"id"`
	AppliedAt   string `json:"appliedAt"`
	CompletedAt string `json:"completedAt"`
}

// DocumentResult binds the exact result bytes.
type DocumentResult struct {
	SchemaVersion string `json:"schemaVersion"`
	Digest        string `json:"digest"`
}

// Statement is provenance.json, an in-toto Statement v1.
type Statement struct {
	Type          string    `json:"_type"`
	Subject       []Subject `json:"subject"`
	PredicateType string    `json:"predicateType"`
	Predicate     Predicate `json:"predicate"`
}

// Subject is one file that a statement describes.
type Subject struct {
	Name   string        `json:"name"`
	Digest SubjectDigest `json:"digest"`
}

// SubjectDigest holds the digest in the notation of in-toto.
type SubjectDigest struct {
	SHA256 string `json:"sha256"`
}

// Predicate is the recorded origin of a result.
type Predicate struct {
	Deployment Named    `json:"deployment"`
	Lock       Digest   `json:"lock"`
	Template   Template `json:"template"`
	Inputs     []Input  `json:"inputs"`
	Plan       Plan     `json:"plan"`
	Run        Run      `json:"run"`
	Stages     []Stage  `json:"stages"`
	Evidence   Evidence `json:"evidence"`
}

// Digest is the digest of one file.
type Digest struct {
	Digest string `json:"digest"`
}

// Template identifies the locked template.
type Template struct {
	Source string `json:"source"`
	Commit string `json:"commit,omitempty"`
	Digest string `json:"digest"`
}

// Input is one native input file of the deployment.
type Input struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

// Plan identifies the reviewed plan.
type Plan struct {
	ID           string `json:"id"`
	Intent       string `json:"intent"`
	Digest       string `json:"digest"`
	RecordDigest string `json:"recordDigest"`
}

// Run is the outcome of the run.
type Run struct {
	ID          string `json:"id"`
	Operation   string `json:"operation"`
	State       string `json:"state"`
	PlannedAt   string `json:"plannedAt"`
	AppliedAt   string `json:"appliedAt"`
	CompletedAt string `json:"completedAt"`
}

// Stage is one completed stage with the programs that carried it out.
type Stage struct {
	Operation  string `json:"operation"`
	State      string `json:"state"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt"`
	Ainfra     Tool   `json:"ainfra"`
	Engine     *Tool  `json:"engine,omitempty"`
}

// Tool is one exact program. ainfra itself has no name here.
type Tool struct {
	Name             string `json:"name,omitempty"`
	Version          string `json:"version"`
	ExecutableDigest string `json:"executableDigest"`
}

// Evidence binds the retained manifest of the run evidence.
type Evidence struct {
	Files  int    `json:"files"`
	Digest string `json:"digest"`
}

// URI returns the address of one exact run.
func URI(deployment, run string) string { return "ainfra://" + deployment + "/runs/" + run }

// Timestamp formats a time in the notation of all handover documents.
func Timestamp(value time.Time) string { return value.UTC().Format(timeLayout) }

// Hash returns the digest of exact bytes.
func Hash(contents []byte) string {
	digest := sha256.Sum256(contents)
	return "sha256:" + hex.EncodeToString(digest[:])
}

// Describe creates the target description. It depends only on its arguments.
func Describe(result []byte, targets map[string]inventory.Target, deployment Named, run Run) Document {
	return Document{APIVersion: targetAPIVersion, URI: URI(deployment.Name, run.ID), Deployment: deployment,
		Run:     DocumentRun{ID: run.ID, AppliedAt: run.AppliedAt, CompletedAt: run.CompletedAt},
		Result:  DocumentResult{SchemaVersion: inventory.SchemaVersion2, Digest: Hash(result)},
		Targets: targets}
}

// Attest creates the statement about exact result and target bytes.
func Attest(result, target []byte, predicate Predicate) Statement {
	return Statement{Type: statementType, PredicateType: predicateType, Predicate: predicate,
		Subject: []Subject{subject(ResultFile, result), subject(TargetFile, target)}}
}

func subject(name string, contents []byte) Subject {
	return Subject{Name: name, Digest: SubjectDigest{SHA256: Hash(contents)[len("sha256:"):]}}
}

// Encode returns the bytes of one document.
func Encode(document any) ([]byte, error) {
	contents, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(contents, '\n'), nil
}

// Files holds the exact documents of one handover. Envelope is nil when the
// handover is not signed.
type Files struct{ Result, Target, Provenance, Envelope []byte }

// Content is a handover whose documents are valid and agree with each other.
type Content struct {
	Target    Document
	Statement Statement
	envelope  *signature.Envelope
}

// Read decodes a handover and checks that its documents describe the same
// result, targets, and run. It does not decide about trust.
func (files Files) Read() (Content, error) {
	var content Content
	result, err := inventory.Parse(files.Result)
	if err != nil {
		return Content{}, Fail(CodeInvalid, "%s is invalid: %s", ResultFile, err)
	}
	if result.SchemaVersion != inventory.SchemaVersion2 {
		return Content{}, Fail(CodeInvalid, "%s has no targets", ResultFile)
	}
	if err := inventory.DecodeClosed(files.Target, &content.Target); err != nil {
		return Content{}, Fail(CodeInvalid, "%s is invalid: %s", TargetFile, err)
	}
	if err := content.Target.validate(); err != nil {
		return Content{}, Fail(CodeInvalid, "%s is invalid: %s", TargetFile, err)
	}
	if err := inventory.DecodeClosed(files.Provenance, &content.Statement); err != nil {
		return Content{}, Fail(CodeInvalid, "%s is invalid: %s", ProvenanceFile, err)
	}
	if err := content.Statement.validate(); err != nil {
		return Content{}, Fail(CodeInvalid, "%s is invalid: %s", ProvenanceFile, err)
	}
	if files.Envelope != nil {
		if content.envelope, err = signature.Read(files.Envelope, payloadType); err != nil {
			return Content{}, Fail(CodeInvalid, "%s is invalid: %s", EnvelopeFile, err)
		}
	}
	for index, contents := range [][]byte{files.Result, files.Target} {
		if expected := content.Statement.Subject[index]; expected != subject(expected.Name, contents) {
			return Content{}, Fail(CodeUntrusted, "%s differs from the digest in %s", expected.Name, ProvenanceFile)
		}
	}
	predicate := content.Statement.Predicate
	expected := Describe(files.Result, result.Targets, predicate.Deployment, predicate.Run)
	if !reflect.DeepEqual(content.Target, expected) {
		return Content{}, Fail(CodeUntrusted, "%s does not agree with %s and %s", TargetFile, ResultFile, ProvenanceFile)
	}
	return content, nil
}
