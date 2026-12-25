package command

import (
	"flag"
	"io"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/output"
)

func runCatalogBuild(arguments, controlArguments, files []string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	flags := flag.NewFlagSet("catalog build", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "", "configuration path")
	directory := flags.String("to", "", "new catalog directory")
	previous := flags.String("previous", "", "last published catalog")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if len(files) != 1 || *directory == "" {
		return failInvocation(arguments, "catalog build requires FILE and --to DIRECTORY", options.IO)
	}
	if options.CatalogBuild == nil {
		return failInvocation(arguments, "catalog build is unavailable", options.IO)
	}
	result, err := options.CatalogBuild(app.CatalogBuildRequest{File: files[0], Directory: *directory,
		Previous: *previous, ConfigPath: *configPath})
	if err != nil {
		return fail(output.CommandCatalogBuild, diagnostic.Diagnostic{Code: "AINFRA-E3001",
			Severity: diagnostic.SeverityError, Message: err.Error(), Component: "catalog",
			NextAction: "Correct the template or its Git source and build the catalog again."},
			ExitInvalidInput, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandCatalogBuild, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}

func runCatalogVerify(arguments, controlArguments, directories []string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	flags := flag.NewFlagSet("catalog verify", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	policy := flags.String("policy", "", "policy of the consumer")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if len(directories) != 1 || *policy == "" {
		return failInvocation(arguments, "catalog verify requires DIRECTORY and --policy FILE", options.IO)
	}
	if options.CatalogVerify == nil {
		return failInvocation(arguments, "catalog verify is unavailable", options.IO)
	}
	result, err := options.CatalogVerify(app.CatalogVerifyRequest{Directory: directories[0], Policy: *policy})
	if err != nil {
		return fail(output.CommandCatalogVerify, diagnostic.Diagnostic{Code: "AINFRA-E7801",
			Severity: diagnostic.SeverityError, Message: err.Error(), Component: "catalog",
			NextAction: "Correct the policy, or obtain the catalog from its publisher again."},
			ExitInvalidInput, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandCatalogVerify, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}
