package command

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/projectious-work/ainfra/internal/completion"
	"github.com/projectious-work/ainfra/internal/diagnostic"
	"github.com/projectious-work/ainfra/internal/editor"
	"github.com/projectious-work/ainfra/internal/output"
)

func runSchemaExport(arguments, controlArguments []string, renderOptions output.RenderOptions, options Options) ExitCode {
	flags := flag.NewFlagSet("schema export", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	directory := flags.String("to", "", "new directory")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if *directory == "" {
		return failInvocation(arguments, "schema export requires --to DIRECTORY", options.IO)
	}
	if options.SchemaExport == nil {
		return failInvocation(arguments, "schema export is unavailable", options.IO)
	}
	result, err := options.SchemaExport(*directory)
	if err != nil {
		return fail(output.CommandSchemaExport, diagnostic.Diagnostic{Code: "AINFRA-E8101",
			Severity: diagnostic.SeverityError, Message: err.Error(), Component: "schema",
			NextAction: "Name a directory that does not exist yet, in one that does."},
			ExitInvalidInput, nil, err, renderOptions, options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandSchemaExport, result), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}

func runCompletion(arguments, controlArguments []string, shell string, renderOptions output.RenderOptions,
	options Options,
) ExitCode {
	if len(controlArguments) != 0 {
		return failInvocation(arguments, "completion accepts no configuration options", options.IO)
	}
	script, err := completion.Script(shell, completionTopics())
	if err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if output.Render(options.IO.Stdout, output.Success(output.CommandCompletion,
		output.Completion{Shell: shell, Script: script}), renderOptions) != nil {
		return ExitOperationFailed
	}
	return ExitSuccess
}

func runEditorServe(arguments, renderArguments, controlArguments []string, options Options) ExitCode {
	flags := flag.NewFlagSet("editor serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	stdio := flags.Bool("stdio", false, "serve LSP over standard input and output")
	configPath := flags.String("config", "", "configuration path")
	if err := flags.Parse(controlArguments); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	if !*stdio || len(renderArguments) != 0 {
		return failInvocation(arguments, "editor serve requires --stdio and has no output format", options.IO)
	}
	// The directory of a file selects its contract, never the environment.
	if err := os.Unsetenv("AINFRA_PROJECT"); err != nil {
		return failInvocation(arguments, err.Error(), options.IO)
	}
	clean, err := editor.Serve(options.Context, options.IO.Stdin, options.IO.Stdout, editor.Options{
		Version: options.Build.Version, Check: editorCheck(options, *configPath), Problems: options.IO.Stderr})
	if err != nil {
		_, _ = fmt.Fprintf(options.IO.Stderr, "AINFRA-E8102: editor server failed: %s\n", err)
		return ExitOperationFailed
	}
	if !clean {
		return ExitOperationFailed
	}
	return ExitSuccess
}

// editorCheck runs the doctor command and reads its JSON result, so that an
// editor always shows the findings of the command line.
func editorCheck(options Options, configPath string) editor.Check {
	return func(kind, directory string) ([]diagnostic.Diagnostic, error) {
		var result bytes.Buffer
		options.Operational = nil
		options.IO = IO{Stdin: strings.NewReader(""), Stdout: &result, Stderr: io.Discard}
		arguments := []string{"doctor", kind, "--format", "json"}
		if configPath != "" {
			arguments = append(arguments, "--config", configPath)
		}
		Run(append(arguments, "--", directory), options)
		var envelope struct {
			Result      *output.Doctor          `json:"result"`
			Diagnostics []diagnostic.Diagnostic `json:"diagnostics"`
		}
		if err := json.Unmarshal(result.Bytes(), &envelope); err != nil {
			return nil, fmt.Errorf("read the doctor result: %w", err)
		}
		if envelope.Result == nil {
			return envelope.Diagnostics, nil
		}
		return envelope.Result.Findings, nil
	}
}

// completionTopics turns the static help into the input of the scripts, so
// that both always list the same commands and options.
func completionTopics() []completion.Topic {
	optionValues := map[string][]string{
		"LEVEL":  {"error", "warn", "info", "debug", "trace"},
		"SOURCE": {"ainfra", "opentofu", "ansible-runner"},
		"STREAM": {"stdout", "stderr", "events"},
	}
	paths := map[string]bool{"PATH": true, "FILE": true, "DIRECTORY": true}
	topics := make([]completion.Topic, 0, len(helpTopics()))
	for name, help := range helpTopics() {
		topic := completion.Topic{Name: name}
		for _, command := range help.Subcommands {
			topic.Commands = append(topic.Commands, completion.Item{Name: command.Name, Summary: command.Summary})
		}
		for _, option := range help.Options {
			value := completion.Option{Names: option.Names, Summary: option.Summary,
				TakesValue: option.ValueName != "", Path: paths[option.ValueName],
				Values: optionValues[option.ValueName]}
			if strings.Contains(option.ValueName, "|") {
				value.Values = strings.Split(option.ValueName, "|")
			}
			topic.Options = append(topic.Options, value)
		}
		for _, argument := range help.Arguments {
			if argument.Name == "SHELL" {
				topic.Values = completion.Shells()
			} else {
				topic.Path = true
			}
		}
		topics = append(topics, topic)
	}
	sort.Slice(topics, func(left, right int) bool { return topics[left].Name < topics[right].Name })
	return topics
}
