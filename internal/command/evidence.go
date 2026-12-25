package command

import (
	"errors"
	"flag"
	"io"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/evidenceexport"
	"github.com/projectious-work/ainfra/internal/output"
)

func runEvidenceExport(arguments, controlArguments, targets []string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	flags := flag.NewFlagSet("evidence export", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	projectPath := flags.String("project", "", "deployment project")
	configPath := flags.String("config", "", "configuration path")
	directory := flags.String("to", "", "new export directory")
	var runs []string
	flags.Func("run", "exact run ID", func(value string) error {
		// An empty value must not widen the selection to all runs.
		if value == "" {
			return errors.New("run ID is required")
		}
		runs = append(runs, value)
		return nil
	})
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if *directory == "" {
		return failInvocation(arguments, "evidence export requires --to DIRECTORY", options.IO)
	}
	if options.EvidenceExport == nil {
		return failInvocation(arguments, "evidence export is unavailable", options.IO)
	}
	request := app.EvidenceExportRequest{ProjectPath: *projectPath, ConfigPath: *configPath,
		RunIDs: runs, Directory: *directory}
	if len(targets) == 1 {
		request.Target = targets[0]
	}
	result, err := options.EvidenceExport(request)
	if err != nil {
		return fail(output.CommandEvidenceExport, diagnostic.Diagnostic{Code: evidenceexport.CodeStorage,
			Severity: diagnostic.SeverityError, Message: err.Error(), Component: "evidence",
			NextAction: "Check the run storage of this deployment, then export again."},
			ExitOperationFailed, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandEvidenceExport, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}

func runEvidenceVerify(arguments, controlArguments, directories []string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	flags := flag.NewFlagSet("evidence verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	policy := flags.String("policy", "", "policy of the recipient")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if len(directories) != 1 || *policy == "" {
		return failInvocation(arguments, "evidence verify requires DIRECTORY and --policy FILE", options.IO)
	}
	if options.EvidenceVerify == nil {
		return failInvocation(arguments, "evidence verify is unavailable", options.IO)
	}
	result, err := options.EvidenceVerify(app.EvidenceVerifyRequest{Directory: directories[0], Policy: *policy})
	if err != nil {
		return fail(output.CommandEvidenceVerify, diagnostic.Diagnostic{Code: evidenceexport.CodeInvalid,
			Severity: diagnostic.SeverityError, Message: err.Error(), Component: "evidence",
			NextAction: "Correct the policy, or obtain the complete export from its producer again."},
			ExitInvalidInput, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandEvidenceVerify, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}
