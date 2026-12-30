package output

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/migration"
	"github.com/projectious-work/ainfra/internal/security"
)

// Style selects a human-readable presentation style.
type Style string

const (
	// StyleAuto selects rich output only for a capable terminal.
	StyleAuto Style = "auto"
	// StyleRich selects decorated terminal output.
	StyleRich Style = "rich"
	// StylePlain selects stable undecorated output.
	StylePlain Style = "plain"
)

// Format selects human-oriented text or the machine-result protocol.
type Format string

const (
	// FormatText selects human-readable output.
	FormatText Format = "text"
	// FormatJSON selects the versioned machine-result envelope.
	FormatJSON Format = "json"
)

// ColorMode controls whether terminal color may be used.
type ColorMode string

const (
	// ColorAuto enables color only when terminal capabilities permit it.
	ColorAuto ColorMode = "auto"
	// ColorAlways requests color output.
	ColorAlways ColorMode = "always"
	// ColorNever disables color output.
	ColorNever ColorMode = "never"
)

// RenderOptions describe the selected presentation without changing results.
type RenderOptions struct {
	Format     Format
	Style      Style
	Color      ColorMode
	IsTerminal bool
	// Redactor removes acquired credentials from every field value.
	Redactor *security.Redactor
}

// Render writes one semantic result in the selected presentation.
func Render(writer io.Writer, envelope Envelope, options RenderOptions) error { //nolint:funlen // Predates the limit; split it with its next change.
	envelope.Result = options.Redactor.Value(envelope.Result)
	envelope.Diagnostics, _ = options.Redactor.Value(envelope.Diagnostics).([]diagnostic.Diagnostic)
	if options.Format == FormatJSON {
		encoder := json.NewEncoder(writer)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(envelope)
	}

	style := options.Style
	if style == StyleAuto {
		if options.IsTerminal {
			style = StyleRich
		} else {
			style = StylePlain
		}
	}

	switch result := envelope.Result.(type) {
	case Plan:
		_, err := fmt.Fprintf(
			writer, "saved %s plan %s for %s\nplan digest %s\nnext: %s\n",
			result.Intent, result.RunID, result.Deployment.Name, result.PlanDigest,
			strings.Join(result.NextCommands, "\nnext: "),
		)
		return err
	case Execution:
		_, err := fmt.Fprintf(writer, "%s %s for %s: %s\n",
			result.Operation, result.RunID, result.Deployment.Name, result.ExecutionOutcome)
		return err
	case Logs:
		for _, record := range result.Records {
			if _, err := fmt.Fprintln(writer, record); err != nil {
				return err
			}
		}
		return nil
	case Status:
		for _, run := range result.Runs {
			if _, err := fmt.Fprintf(writer, "%s %s: %s\n",
				run.RunID, run.Operation, run.ExecutionOutcome); err != nil {
				return err
			}
		}
		return nil
	case Artifact:
		if result.Applicability == "not-applicable" {
			_, err := fmt.Fprintf(writer, "%s for %s: not applicable (%s)\n",
				envelope.Command, result.Deployment.Name, result.Reason)
			return err
		}
		_, err := fmt.Fprintf(writer, "%s %s for %s\ndigest %s\n",
			result.Artifact.Kind, result.Artifact.Path, result.Deployment.Name,
			result.ContentDigest)
		return err
	case TargetExport:
		if result.Applicability == "not-applicable" {
			_, err := fmt.Fprintf(writer, "target export for %s: not applicable (%s)\n",
				result.Deployment.Name, result.Reason)
			return err
		}
		state := "not signed"
		if result.Signed != nil && *result.Signed {
			state = "signed"
		}
		_, err := fmt.Fprintf(writer, "exported %s\ndirectory %s\n%s\n", result.URI, result.Directory, state)
		return err
	case CatalogBuild:
		state := "not signed"
		if result.Signed {
			state = "signed"
		}
		_, err := fmt.Fprintf(writer, "built catalog %s, sequence %d, with %d template versions\ndirectory %s\n%s\n",
			result.Name, result.Sequence, result.Templates, result.Directory, state)
		return err
	case CatalogVerification:
		return renderCatalog(writer, result)
	case TargetVerification:
		trust := result.Trust
		if len(result.Signers) > 0 {
			trust += " by " + strings.Join(result.Signers, ", ")
		}
		text := fmt.Sprintf("verified %s\ntrust %s\ncompleted %s\n", result.URI, trust, result.CompletedAt)
		for _, target := range result.Targets {
			text += fmt.Sprintf("target %s: %s\n", target.Name, strings.Join(target.Capabilities, ", "))
		}
		_, err := io.WriteString(writer, text+
			"This confirms what the producer recorded. It does not prove that the infrastructure still exists unchanged.\n")
		return err
	case EvidenceExport:
		state := "not signed"
		if result.Signed {
			state = "signed"
		}
		_, err := fmt.Fprintf(writer, "exported evidence of %s\ndirectory %s\n%s\n%s", result.Deployment.Name,
			result.Directory, state, evidenceRuns(result.Runs))
		return err
	case EvidenceVerification:
		trust := result.Trust
		if len(result.Signers) > 0 {
			trust += " by " + strings.Join(result.Signers, ", ")
		}
		_, err := fmt.Fprintf(writer, "verified evidence of %s\ntrust %s\nexported %s\nselection %s\n%s"+
			"This confirms what ainfra recorded. It does not prove that the record is complete "+
			"or that the infrastructure is in this state now.\n",
			result.Deployment, trust, result.ExportedAt, result.Selection, evidenceRuns(result.Runs))
		return err
	case Template:
		state := "unchanged"
		if result.Changed {
			state = "written"
		}
		if result.Preview {
			state = "preview: the lock would change"
			if !result.Changed {
				state = "preview: the lock would not change"
			}
		}
		if envelope.Command == CommandTemplateMigrate {
			_, err := fmt.Fprintf(writer, "template %s uses contract %s, target %s\nautomatic changes %d\n%s",
				result.Source, result.ResolvedRevision, result.TargetContractVersion,
				*result.ChangeCount, findingText(result.Findings))
			return err
		}
		operation := "lock"
		if envelope.Command == CommandTemplateUpdate {
			operation = "update"
		}
		_, err := fmt.Fprintf(
			writer, "template %s %s\nsource %s\nresolved %s\ndigest %s\n",
			operation, state, result.Source, result.ResolvedRevision, result.ContentDigest,
		)
		if err != nil || result.Upgrade == nil {
			return err
		}
		_, err = io.WriteString(writer, upgradeText(*result.Upgrade))
		return err
	case Init:
		_, err := fmt.Fprintf(
			writer, "initialized deployment %s at %s\n", result.Deployment.Name,
			result.Deployment.Root,
		)
		if err != nil {
			return err
		}
		for _, path := range result.CreatedPaths {
			if _, err = fmt.Fprintf(writer, "created %s\n", path); err != nil {
				return err
			}
		}
		return nil
	case Doctor:
		_, err := fmt.Fprintf(
			writer,
			"doctor %s: %d pass, %d skip, %d warning, %d fail\n",
			result.Scope, result.Summary.Pass, result.Summary.Skip,
			result.Summary.Warning, result.Summary.Fail,
		)
		if err != nil {
			return err
		}
		for _, finding := range result.Findings {
			if _, err = fmt.Fprintf(writer, "%s %s: %s\n", finding.Status, finding.Code, finding.Message); err != nil {
				return err
			}
			if finding.NextAction != "" {
				if _, err = fmt.Fprintf(writer, "  next: %s\n", finding.NextAction); err != nil {
					return err
				}
			}
		}
		if result.EffectiveConfiguration != nil {
			keys := make([]string, 0, len(result.EffectiveConfiguration.Values))
			for key := range result.EffectiveConfiguration.Values {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				value := result.EffectiveConfiguration.Values[key]
				if _, err = fmt.Fprintf(
					writer, "%s = %s (%s)\n", key, value.DisplayValue, value.Source,
				); err != nil {
					return err
				}
			}
		}
		return nil
	case Help:
		_, err := fmt.Fprintf(writer, "%s\n\nUsage:\n  %s\n", result.Summary, result.Usage)
		if err != nil {
			return err
		}
		if len(result.Subcommands) > 0 {
			if _, err = io.WriteString(writer, "\nCommands:\n"); err != nil {
				return err
			}
			for _, command := range result.Subcommands {
				if _, err = fmt.Fprintf(writer, "  %-18s %s\n", command.Name, command.Summary); err != nil {
					return err
				}
			}
		}
		if len(result.Arguments) > 0 {
			if _, err = io.WriteString(writer, "\nArguments:\n"); err != nil {
				return err
			}
			for _, argument := range result.Arguments {
				if _, err = fmt.Fprintf(writer, "  %-18s %s\n", argument.Name, argument.Summary); err != nil {
					return err
				}
			}
		}
		if len(result.Options) > 0 {
			if _, err = io.WriteString(writer, "\nOptions:\n"); err != nil {
				return err
			}
			for _, option := range result.Options {
				names := strings.Join(option.Names, ", ")
				if option.ValueName != "" {
					names += " " + option.ValueName
				}
				if _, err = fmt.Fprintf(writer, "  %-18s %s\n", names, option.Summary); err != nil {
					return err
				}
			}
		}
		return nil
	case SchemaExport:
		_, err := fmt.Fprintf(writer, "exported %d files\ndirectory %s\n", len(result.Files), result.Directory)
		return err
	case Completion:
		_, err := io.WriteString(writer, result.Script)
		return err
	case Version:
		contracts := fmt.Sprintf("documents %s; results %s; standard output %s",
			strings.Join(result.SupportedContractVersions.DocumentAPIVersions, ", "),
			strings.Join(result.SupportedContractVersions.ResultAPIVersions, ", "),
			strings.Join(result.SupportedContractVersions.StandardOutputSchemaVersions, ", "))
		if style == StyleRich {
			_, err := fmt.Fprintf(writer, "ainfra %s\n  commit: %s\n  built: %s\n  go: %s\n  platform: %s\n  contracts: %s\n", result.Version, result.Commit, result.BuiltAt, result.GoVersion, result.Platform, contracts)
			return err
		}
		_, err := fmt.Fprintf(writer, "ainfra %s\ncommit %s\nbuilt %s\ngo %s\nplatform %s\ncontracts %s\n", result.Version, result.Commit, result.BuiltAt, result.GoVersion, result.Platform, contracts)
		return err
	default:
		return fmt.Errorf("render unsupported result for %s", envelope.Command)
	}
}

func evidenceRuns(runs EvidenceRuns) string {
	return fmt.Sprintf("runs: %d planned, %d succeeded, %d failed, %d with unknown outcome, %d unreadable\n"+
		"Succeeded covers the stages that ran, which can be fewer than a complete deployment has.\n",
		runs.Planned, runs.Succeeded, runs.Failed, runs.Unknown, runs.Unreadable)
}

func upgradeText(upgrade TemplateUpgrade) string {
	text := fmt.Sprintf("version %s to %s\n", upgrade.From.Version, upgrade.To.Version)
	if upgrade.Comparison == "candidate-only" {
		text += "The locked template is not in the cache, so only the needs of the new one are known.\n"
	}
	text += findingText(upgrade.Findings)
	if upgrade.ManifestPatch != "" {
		text += upgrade.ManifestPatch
	}
	if upgrade.Ready {
		return text + "ready: review the next plan with 'ainfra plan'\n"
	}
	return text + "not ready: 'ainfra plan' fails until every required item is resolved\n"
}

func findingText(findings []migration.Finding) string {
	var text strings.Builder
	for _, finding := range findings {
		_, _ = fmt.Fprintf(&text, "[%s] %s: %s\n", finding.Action, finding.ID, finding.Message)
		if finding.NextAction != "" {
			text.WriteString("  next: " + finding.NextAction + "\n")
		}
	}
	return text.String()
}

func renderCatalog(writer io.Writer, result CatalogVerification) error {
	trust := result.Trust
	if len(result.Signers) > 0 {
		trust += " by " + strings.Join(result.Signers, ", ")
	}
	text := fmt.Sprintf("catalog %s, sequence %d, issued %s\n%s\n", result.Name, result.Sequence, result.IssuedAt, trust)
	for _, entry := range result.Templates {
		text += fmt.Sprintf("%s %s: %s", entry.Name, entry.Version, entry.State)
		if len(entry.Refusals) > 0 {
			text += ", refused (" + strings.Join(entry.Refusals, ", ") + ")"
		}
		if !entry.Supported {
			text += ", not supported by this ainfra version"
		}
		text += fmt.Sprintf("\n  source %s\n  ref %s\n", entry.Source, entry.Ref)
		if entry.Reason != "" {
			text += "  reason: " + entry.Reason + "\n"
		}
		if entry.Replacement != "" {
			text += "  replacement: " + entry.Replacement + "\n"
		}
	}
	text += "The publisher recorded this list. A signature does not prove that a template is free of errors.\n"
	_, err := io.WriteString(writer, text)
	return err
}
