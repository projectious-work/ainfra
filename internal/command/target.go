package command

import (
	"flag"
	"io"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/output"
)

func runTargetExport(arguments, controlArguments, targets []string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	flags := flag.NewFlagSet("target export", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	projectPath := flags.String("project", "", "deployment project")
	configPath := flags.String("config", "", "configuration path")
	runID := flags.String("run", "", "exact applied run ID")
	directory := flags.String("to", "", "new handover directory")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if *runID == "" || *directory == "" {
		return failInvocation(arguments, "target export requires --run RUN_ID and --to DIRECTORY", options.IO)
	}
	if options.TargetExport == nil {
		return failInvocation(arguments, "target export is unavailable", options.IO)
	}
	request := app.TargetExportRequest{Directory: *directory, ArtifactRequest: app.ArtifactRequest{
		ProjectPath: *projectPath, ConfigPath: *configPath, RunID: *runID}}
	if len(targets) == 1 {
		request.Target = targets[0]
	}
	result, err := options.TargetExport(request)
	if err != nil {
		return fail(output.CommandTargetExport, diagnostic.Diagnostic{Code: "AINFRA-E4101",
			Severity: diagnostic.SeverityError, Message: err.Error(), Component: "target",
			NextAction: "Inspect the applied run binding and retained artifacts."},
			ExitOperationFailed, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandTargetExport, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}

func runTargetVerify(arguments, controlArguments, directories []string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	flags := flag.NewFlagSet("target verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	policy := flags.String("policy", "", "policy of the consumer")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if len(directories) != 1 || *policy == "" {
		return failInvocation(arguments, "target verify requires DIRECTORY and --policy FILE", options.IO)
	}
	if options.TargetVerify == nil {
		return failInvocation(arguments, "target verify is unavailable", options.IO)
	}
	result, err := options.TargetVerify(app.TargetVerifyRequest{Directory: directories[0], Policy: *policy})
	if err != nil {
		return fail(output.CommandTargetVerify, diagnostic.Diagnostic{Code: "AINFRA-E7010",
			Severity: diagnostic.SeverityError, Message: err.Error(), Component: "target",
			NextAction: "Correct the policy, or obtain the complete handover from its producer again."},
			ExitInvalidInput, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandTargetVerify, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}
