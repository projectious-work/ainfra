package command

import (
	"fmt"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/credential"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/policy"
	"github.com/projectious-work/ainfra/internal/security"
)

// failExecution reports a lifecycle operation that started and has a result.
func failExecution(command output.Command, base diagnostic.Diagnostic, result output.Execution,
	err error, renderOptions output.RenderOptions, streams IO,
) ExitCode {
	exit := ExitOperationFailed
	if result.ExecutionOutcome == "interrupted" {
		base.Code, exit = "AINFRA-E0006", ExitInterrupted
	}
	return fail(command, base, exit, result, err, renderOptions, streams)
}

// fail renders one unsuccessful command. The base diagnostic describes every
// cause without a code of its own. Of several exit codes, the highest applies.
func fail(command output.Command, base diagnostic.Diagnostic, baseExit ExitCode, result any,
	err error, renderOptions output.RenderOptions, streams IO,
) ExitCode {
	diagnostics, credentialExit, baseApplies := app.FailureDiagnostics(err, base)
	exit := ExitCode(credentialExit)
	if baseApplies || baseExit == ExitInterrupted {
		exit = max(exit, baseExit)
	}
	if renderOptions.Format != output.FormatJSON {
		for _, value := range diagnostics {
			_, _ = fmt.Fprint(streams.Stderr, renderOptions.Redactor.String(failureText(value)))
		}
		if result == nil || baseApplies {
			return exit
		}
		// The operation reached its outcome, so its result stays useful.
	}
	envelope := output.Failure(command, diagnostics...)
	if result != nil {
		envelope = output.PartialFailure(command, result, diagnostics...)
	}
	if output.Render(streams.Stdout, envelope, renderOptions) != nil {
		return ExitOperationFailed
	}
	return exit
}

// credentialOutcome replaces the code and exit code of a refused contract when
// the cause is a policy check or a credential failure.
func credentialOutcome(err error, code string, exit ExitCode) (string, ExitCode) {
	if failures := policy.Failures(err); len(failures) > 0 {
		return failures[0].Code, ExitCode(failures[0].ExitCode())
	}
	if failures, _ := credential.Failures(err); len(failures) > 0 {
		return failures[0].Code, ExitCode(failures[0].ExitCode())
	}
	return code, exit
}

// failureText is the printable text form of one diagnostic, with its position.
func failureText(value diagnostic.Diagnostic) string {
	text := value.Code + ": " + value.Message + "\n"
	if position := value.Position(); position != "" {
		text += "  at " + position + "\n"
	}
	return security.Printable(text)
}
