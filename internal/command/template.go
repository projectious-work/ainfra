package command

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/output"
)

// bindingFlag collects the values of --bind.
func bindingFlag(bindings map[string]string) func(string) error {
	return func(value string) error {
		slot, profile, err := credential.ParseBinding(value)
		if err != nil {
			return err
		}
		if _, doubled := bindings[slot]; doubled {
			return fmt.Errorf("the slot %q is named twice", slot)
		}
		bindings[slot] = profile
		return nil
	}
}

func runTemplateMigrate(arguments, controlArguments, sources []string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	flags := flag.NewFlagSet("template migrate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "", "configuration path")
	version := flags.String("to", "", "target contract version")
	// The contract has no automatic change yet, so writing changes nothing.
	_ = flags.Bool("write", false, "apply automatic changes")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if len(sources) != 1 || *version == "" {
		return failInvocation(arguments, "template migrate requires SOURCE and --to VERSION", options.IO)
	}
	if options.TemplateMigrate == nil {
		return failInvocation(arguments, "template migrate is unavailable", options.IO)
	}
	result, err := options.TemplateMigrate(app.TemplateMigrateRequest{Source: sources[0],
		TargetVersion: *version, ConfigPath: *configPath})
	if err != nil {
		base := diagnostic.Diagnostic{Code: "AINFRA-E3001", Severity: diagnostic.SeverityError,
			Message: err.Error(), Component: "template-migrate",
			NextAction: "Correct the configuration and rerun 'ainfra template migrate'."}
		var refused *app.UpgradeFailure
		if errors.As(err, &refused) {
			base = refused.Diagnostic("template-migrate")
		}
		return fail(output.CommandTemplateMigrate, base, ExitInvalidInput, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandTemplateMigrate, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}
