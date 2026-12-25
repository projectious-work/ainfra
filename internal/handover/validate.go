package handover

import (
	"errors"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/projectious-work/ainfra/internal/inventory"
)

var (
	namePattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	runPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{15,127}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	commitPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

	errMember = errors.New("a member has an unsupported value")
)

func (document Document) validate() error {
	if document.APIVersion != targetAPIVersion || !namePattern.MatchString(document.Deployment.Name) ||
		!runPattern.MatchString(document.Run.ID) || document.URI != URI(document.Deployment.Name, document.Run.ID) ||
		document.Result.SchemaVersion != inventory.SchemaVersion2 ||
		!digests(document.Deployment.Digest, document.Result.Digest) ||
		!times(document.Run.AppliedAt, document.Run.CompletedAt) {
		return errMember
	}
	return inventory.ValidateTargets(document.Targets)
}

func (statement Statement) validate() error {
	predicate := statement.Predicate
	if statement.Type != statementType || statement.PredicateType != predicateType ||
		len(statement.Subject) != 2 || statement.Subject[0].Name != ResultFile ||
		statement.Subject[1].Name != TargetFile {
		return errors.New("the statement has an unsupported type or subject")
	}
	if !digests("sha256:"+statement.Subject[0].Digest.SHA256, "sha256:"+statement.Subject[1].Digest.SHA256,
		predicate.Deployment.Digest, predicate.Lock.Digest, predicate.Template.Digest,
		predicate.Plan.Digest, predicate.Plan.RecordDigest, predicate.Evidence.Digest) ||
		!namePattern.MatchString(predicate.Deployment.Name) || predicate.Template.Source == "" ||
		predicate.Template.Commit != "" && !commitPattern.MatchString(predicate.Template.Commit) ||
		!runPattern.MatchString(predicate.Plan.ID) || predicate.Plan.Intent != "apply" ||
		predicate.Evidence.Files < 1 {
		return errMember
	}
	for _, input := range predicate.Inputs {
		if input.Path == "" || path.IsAbs(input.Path) ||
			slices.Contains(strings.Split(input.Path, "/"), "..") || !digests(input.Digest) {
			return errors.New("an input is invalid")
		}
	}
	return errors.Join(predicate.Run.validate(), validateStages(predicate.Stages))
}

func (run Run) validate() error {
	if !runPattern.MatchString(run.ID) || run.Operation != "apply" || run.State != "succeeded" ||
		!times(run.PlannedAt, run.AppliedAt, run.CompletedAt) {
		return errors.New("the run is invalid")
	}
	return nil
}

func validateStages(stages []Stage) error {
	operations := map[string]bool{"apply": false, "output": false, "inventory": false,
		"configure": false, "configure-check": false}
	if len(stages) < 2 {
		return errors.New("the statement lacks stages")
	}
	for _, stage := range stages {
		seen, known := operations[stage.Operation]
		if !known || seen || stage.State != "succeeded" || !times(stage.StartedAt, stage.FinishedAt) ||
			stage.Ainfra.Name != "" || !stage.Ainfra.valid() {
			return errors.New("a stage is invalid")
		}
		operations[stage.Operation] = true
		if engine := stage.Engine; engine != nil && (!engine.valid() ||
			engine.Name != "opentofu" && engine.Name != "ansible-runner") {
			return errors.New("the engine of a stage is invalid")
		}
	}
	return nil
}

func (tool Tool) valid() bool { return tool.Version != "" && digests(tool.ExecutableDigest) }

func digests(values ...string) bool {
	return !slices.ContainsFunc(values, func(value string) bool { return !digestPattern.MatchString(value) })
}

func times(values ...string) bool {
	return !slices.ContainsFunc(values, func(value string) bool {
		_, err := time.Parse(timeLayout, value)
		return err != nil
	})
}
