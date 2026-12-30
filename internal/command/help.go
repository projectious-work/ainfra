package command

import (
	"slices"

	"github.com/projectious-work/ainfra/internal/output"
)

func helpFor(topic string) (output.Help, bool) {
	result, found := helpTopics()[topic]
	return result, found
}

func helpTopics() map[string]output.Help { //nolint:funlen // One flat table of help topics.
	options := func(extra ...output.HelpOption) []output.HelpOption {
		return append(extra,
			output.HelpOption{Names: []string{"-v", "-vv", "-vvv"}, Summary: "Increase operational log verbosity."},
			output.HelpOption{Names: []string{"--log-level"}, ValueName: "LEVEL", Summary: "Set operational log level."},
			output.HelpOption{Names: []string{"--log-format"}, ValueName: "text|json", Summary: "Set operational sink format."},
			output.HelpOption{Names: []string{"--log-file"}, ValueName: "PATH", Summary: "Add a rotating file sink."},
			output.HelpOption{Names: []string{"--syslog"}, Summary: "Enable the local syslog sink."},
			output.HelpOption{Names: []string{"--format"}, ValueName: "text|json", Summary: "Select output format."},
			output.HelpOption{Names: []string{"--output-style"}, ValueName: "auto|rich|plain", Summary: "Select text presentation."},
			output.HelpOption{Names: []string{"--color"}, ValueName: "auto|always|never", Summary: "Control terminal color."},
			output.HelpOption{Names: []string{"--help", "-h"}, Summary: "Show static help."},
		)
	}
	argument := func(name, summary string, required bool) []output.HelpArgument {
		return []output.HelpArgument{{Name: name, Required: required, Summary: summary}}
	}
	command := func(topic, usage, summary string, arguments []output.HelpArgument, extra ...output.HelpOption) output.Help {
		if arguments == nil {
			arguments = []output.HelpArgument{}
		}
		return output.Help{Topic: topic, Usage: usage, Summary: summary,
			Subcommands: []output.HelpNamedItem{}, Arguments: arguments, Options: options(extra...)}
	}

	topics := map[string]output.Help{
		"ainfra": {Topic: "ainfra", Usage: "ainfra <command> [options]",
			Summary: "Manage native OpenTofu and Ansible infrastructure templates.",
			Subcommands: []output.HelpNamedItem{
				{Name: "help", Summary: "Show static command help."},
				{Name: "init", Summary: "Create a minimal deployment definition."},
				{Name: "doctor", Summary: "Diagnose ainfra contracts and prerequisites."},
				{Name: "template", Summary: "Manage immutable template sources."},
				{Name: "catalog", Summary: "Publish or verify a list of template versions."},
				{Name: "plan", Summary: "Create a saved apply or destroy plan."},
				{Name: "apply", Summary: "Apply an exact reviewed plan."},
				{Name: "configure", Summary: "Run Ansible configuration."},
				{Name: "deploy", Summary: "Run the applicable deployment stages."},
				{Name: "output", Summary: "Show standardized template output."},
				{Name: "inventory", Summary: "Generate deterministic inventory."},
				{Name: "target", Summary: "Hand over deployment targets to a workload tool."},
				{Name: "evidence", Summary: "Export recorded evidence for audits and support."},
				{Name: "logs", Summary: "Show retained run evidence."},
				{Name: "status", Summary: "Show deployment and run status."},
				{Name: "mcp", Summary: "Serve guarded MCP capabilities."},
				{Name: "destroy", Summary: "Apply an exact reviewed destroy plan."},
				{Name: "schema", Summary: "Export the schemas for an editor."},
				{Name: "editor", Summary: "Show doctor findings in an editor."},
				{Name: "completion", Summary: "Print a shell completion script."},
				{Name: "version", Summary: "Show version and build information."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"doctor": {Topic: "doctor", Usage: "ainfra doctor [--reconcile]",
			Summary: "Diagnose ainfra contracts and execution prerequisites.",
			Subcommands: []output.HelpNamedItem{
				{Name: "all", Summary: "Run all applicable diagnostics."},
				{Name: "deployment", Summary: "Diagnose a deployment."},
				{Name: "template", Summary: "Diagnose a resolved template."},
				{Name: "run", Summary: "Diagnose retained run evidence."},
				{Name: "environment", Summary: "Diagnose the execution environment."},
			}, Arguments: []output.HelpArgument{}, Options: options(deploymentOptions(reconcileOptions()...)...)},
		"template": {Topic: "template", Usage: "ainfra template <command> [options]",
			Summary: "Manage immutable template sources.",
			Subcommands: []output.HelpNamedItem{
				{Name: "lock", Summary: "Lock a template source."},
				{Name: "update", Summary: "Update a template lock."},
				{Name: "migrate", Summary: "Preview a contract migration."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"catalog": {Topic: "catalog", Usage: "ainfra catalog <command> [options]",
			Summary: "Publish or verify a list of recommended and revoked template versions.",
			Subcommands: []output.HelpNamedItem{
				{Name: "build", Summary: "Build a catalog from exact Git commits."},
				{Name: "verify", Summary: "Verify a catalog against a policy and list its templates."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"target": {Topic: "target", Usage: "ainfra target <command> [options]",
			Summary: "Hand over the targets of one infrastructure run to a workload tool. Order: deploy, export, verify, then the plan of the workload tool.",
			Subcommands: []output.HelpNamedItem{
				{Name: "export", Summary: "Export the targets of one exact run."},
				{Name: "verify", Summary: "Verify a handover against a policy."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"evidence": {Topic: "evidence", Usage: "ainfra evidence <command> [options]",
			Summary: "Export what ainfra recorded about runs, without plans, engine output, addresses, or credentials.",
			Subcommands: []output.HelpNamedItem{
				{Name: "export", Summary: "Export the evidence of all or selected runs."},
				{Name: "verify", Summary: "Verify exported evidence against a policy."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"mcp": {Topic: "mcp", Usage: "ainfra mcp <command> [options]",
			Summary: "Serve guarded Model Context Protocol capabilities.",
			Subcommands: []output.HelpNamedItem{
				{Name: "serve", Summary: "Serve the allowlisted registry."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"mcp.serve": command("mcp.serve", "ainfra mcp serve --stdio [--project PATH | --authoring-workspace PATH] [--capability GROUP] [--authorization-trust PATH]",
			"Serve read-only MCP tools over standard input and output.", nil,
			output.HelpOption{Names: []string{"--stdio"}, Summary: "Use newline-delimited stdio transport."},
			output.HelpOption{Names: []string{"--project"}, ValueName: "PATH", Summary: "Select the allowed project root."},
			output.HelpOption{Names: []string{"--authoring-workspace"}, ValueName: "PATH", Summary: "Select the authoring root; requires --capability authoring."},
			output.HelpOption{Names: []string{"--capability"}, ValueName: "GROUP", Summary: "Enable an optional capability group."},
			output.HelpOption{Names: []string{"--authorization-trust"}, ValueName: "PATH", Summary: "Trust Ed25519 MCP approval issuers."}),
		"schema": {Topic: "schema", Usage: "ainfra schema <command> [options]",
			Summary: "Provide the published schemas of this ainfra version.",
			Subcommands: []output.HelpNamedItem{
				{Name: "export", Summary: "Export the schemas into a new directory."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"schema.export": command("schema.export", "ainfra schema export --to DIRECTORY",
			"Export the schemas and their catalog into a new directory.", nil,
			output.HelpOption{Names: []string{"--to"}, ValueName: "DIRECTORY", Summary: "Create this new directory."}),
		"editor": {Topic: "editor", Usage: "ainfra editor <command> [options]",
			Summary: "Show doctor findings in an editor.",
			Subcommands: []output.HelpNamedItem{
				{Name: "serve", Summary: "Serve the Language Server Protocol."},
			}, Arguments: []output.HelpArgument{}, Options: options()},
		"editor.serve": command("editor.serve", "ainfra editor serve --stdio [--config PATH]",
			"Report doctor findings for saved files over the Language Server Protocol.", nil,
			output.HelpOption{Names: []string{"--stdio"}, Summary: "Use standard input and output."}, configOption()),
		"completion": command("completion", "ainfra completion bash|zsh|fish",
			"Print a completion script for a shell.", argument("SHELL", "bash, zsh, or fish.", true)),
		"init":               command("init", "ainfra init [DEPLOYMENT] [options]", "Create a minimal deployment definition.", argument("DEPLOYMENT", "Deployment directory.", false)),
		"doctor.all":         command("doctor.all", "ainfra doctor all [TARGET] [--reconcile]", "Run all applicable diagnostics.", argument("TARGET", "Deployment or project target.", false), deploymentOptions(reconcileOptions()...)...),
		"doctor.deployment":  command("doctor.deployment", "ainfra doctor deployment [TARGET] [--reconcile]", "Diagnose a deployment.", argument("TARGET", "Deployment or project target.", false), deploymentOptions(reconcileOptions()...)...),
		"doctor.template":    command("doctor.template", "ainfra doctor template [TARGET] [--reconcile]", "Diagnose a resolved template.", argument("TARGET", "Deployment or project target.", false), append(reconcileOptions(), configOption())...),
		"doctor.run":         command("doctor.run", "ainfra doctor run [TARGET] [--reconcile]", "Diagnose retained run evidence.", argument("TARGET", "Deployment or project target.", false), deploymentOptions(reconcileOptions()...)...),
		"doctor.environment": command("doctor.environment", "ainfra doctor environment [--reconcile]", "Diagnose the execution environment.", nil, deploymentOptions(reconcileOptions()...)...),
		"template.lock":      command("template.lock", "ainfra template lock [DEPLOYMENT] [options]", "Lock a template source.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions()...),
		"template.update":    command("template.update", "ainfra template update [DEPLOYMENT] [--preview] [--bind SLOT=PROFILE]", "Move a deployment to the selected template and report what changes.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--preview"}, Summary: "Report the update without writing the lock or ainfra.yaml."}, output.HelpOption{Names: []string{"--bind"}, ValueName: "SLOT=PROFILE", Summary: "Add a missing credential binding to ainfra.yaml; repeatable."})...),
		"template.migrate":   command("template.migrate", "ainfra template migrate SOURCE --to VERSION [--write]", "Preview a template contract migration.", argument("SOURCE", "Local template working copy.", true), output.HelpOption{Names: []string{"--to"}, ValueName: "VERSION", Summary: "Select the target contract version."}, output.HelpOption{Names: []string{"--write"}, Summary: "Apply safe deterministic changes."}),
		"plan":               command("plan", "ainfra plan [DEPLOYMENT] [--destroy] [options]", "Create a saved apply or destroy plan.", argument("DEPLOYMENT", "Deployment directory or ainfra.yaml path.", false), deploymentOptions(output.HelpOption{Names: []string{"--destroy"}, Summary: "Create a destroy plan."})...),
		"apply":              command("apply", "ainfra apply [DEPLOYMENT] --plan RUN_ID [options]", "Apply an exact reviewed plan.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--plan"}, ValueName: "RUN_ID", Summary: "Select the reviewed plan."})...),
		"configure":          command("configure", "ainfra configure [DEPLOYMENT] --run RUN_ID [--check]", "Run Ansible configuration.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--run"}, ValueName: "RUN_ID", Summary: "Select the applied run."}, output.HelpOption{Names: []string{"--check"}, Summary: "Run Ansible check mode."})...),
		"deploy":             command("deploy", "ainfra deploy [DEPLOYMENT] --plan RUN_ID [options]", "Run applicable deployment stages.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--plan"}, ValueName: "RUN_ID", Summary: "Select the reviewed plan."})...),
		"output":             command("output", "ainfra output [DEPLOYMENT] --run RUN_ID", "Show standardized template output.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--run"}, ValueName: "RUN_ID", Summary: "Select the retained run."})...),
		"inventory":          command("inventory", "ainfra inventory [DEPLOYMENT] --run RUN_ID", "Generate deterministic inventory.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--run"}, ValueName: "RUN_ID", Summary: "Select the retained run."})...),
		"catalog.build": command("catalog.build", "ainfra catalog build FILE --to DIRECTORY [--previous DIRECTORY]",
			"Build a catalog from exact Git commits into a new directory.", argument("FILE", "Source file of the publisher.", true),
			output.HelpOption{Names: []string{"--to"}, ValueName: "DIRECTORY", Summary: "Create this new catalog directory."},
			output.HelpOption{Names: []string{"--previous"}, ValueName: "DIRECTORY", Summary: "Continue this published catalog."},
			configOption()),
		"catalog.verify": command("catalog.verify", "ainfra catalog verify DIRECTORY --policy FILE",
			"Verify a catalog and list its templates. This does not prove that a template is free of errors.", argument("DIRECTORY", "Catalog directory.", true),
			output.HelpOption{Names: []string{"--policy"}, ValueName: "FILE", Summary: "Select the policy of the consumer."}),
		"target.export": command("target.export", "ainfra target export [DEPLOYMENT] --run RUN_ID --to DIRECTORY",
			"Export the targets of one exact infrastructure run into a new directory.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--run"}, ValueName: "RUN_ID", Summary: "Select the exact infrastructure run."},
				output.HelpOption{Names: []string{"--to"}, ValueName: "DIRECTORY", Summary: "Create this new handover directory."})...),
		"target.verify": command("target.verify", "ainfra target verify DIRECTORY --policy FILE",
			"Verify what the producer of a handover recorded. This does not prove that the infrastructure still exists unchanged.", argument("DIRECTORY", "Handover directory.", true),
			output.HelpOption{Names: []string{"--policy"}, ValueName: "FILE", Summary: "Select the policy of the consumer."}),
		"evidence.export": command("evidence.export", "ainfra evidence export [DEPLOYMENT] --to DIRECTORY [--run RUN_ID]...",
			"Export the evidence of all runs of a deployment, or of selected runs, into a new directory.", argument("DEPLOYMENT", "Deployment directory or manifest.", false),
			deploymentOptions(output.HelpOption{Names: []string{"--to"}, ValueName: "DIRECTORY", Summary: "Create this new export directory."},
				output.HelpOption{Names: []string{"--run"}, ValueName: "RUN_ID", Summary: "Export only this run. Repeat for more runs."})...),
		"evidence.verify": command("evidence.verify", "ainfra evidence verify DIRECTORY --policy FILE",
			"Verify what ainfra recorded. This does not prove that the record is complete.", argument("DIRECTORY", "Export directory.", true),
			output.HelpOption{Names: []string{"--policy"}, ValueName: "FILE", Summary: "Select the policy of the recipient."}),
		"logs":    command("logs", "ainfra logs [DEPLOYMENT] --run RUN_ID [--source SOURCE] [--errors|--raw --stream STREAM]", "Show retained run evidence.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--run"}, ValueName: "RUN_ID", Summary: "Select the retained run."}, output.HelpOption{Names: []string{"--source"}, ValueName: "SOURCE", Summary: "Select an evidence source."}, output.HelpOption{Names: []string{"--errors"}, Summary: "Show attributed errors."}, output.HelpOption{Names: []string{"--raw"}, Summary: "Show sensitive raw evidence."}, output.HelpOption{Names: []string{"--stream"}, ValueName: "STREAM", Summary: "Select a retained stream."}, output.HelpOption{Names: []string{"--non-interactive"}, Summary: "Disable raw-access prompts."}, output.HelpOption{Names: []string{"--yes"}, Summary: "Confirm raw access with --non-interactive."})...),
		"status":  command("status", "ainfra status [DEPLOYMENT] [options]", "Show deployment and run status.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions()...),
		"destroy": command("destroy", "ainfra destroy [DEPLOYMENT] --plan RUN_ID [options]", "Apply an exact reviewed destroy plan.", argument("DEPLOYMENT", "Deployment directory or manifest.", false), deploymentOptions(output.HelpOption{Names: []string{"--plan"}, ValueName: "RUN_ID", Summary: "Select the reviewed destroy plan."})...),
		"version": command("version", "ainfra version [options]", "Show version and build information.", nil),
	}
	// The editor server has no result to format.
	serve := topics["editor.serve"]
	serve.Options = slices.DeleteFunc(serve.Options, func(option output.HelpOption) bool {
		return slices.Contains([]string{"--format", "--output-style", "--color"}, option.Names[0])
	})
	topics["editor.serve"] = serve
	return topics
}

func configOption() output.HelpOption {
	return output.HelpOption{Names: []string{"--config"}, ValueName: "PATH", Summary: "Select a configuration file."}
}

// deploymentOptions are the options of every command that loads a deployment.
func deploymentOptions(extra ...output.HelpOption) []output.HelpOption {
	return append(extra,
		output.HelpOption{Names: []string{"--project"}, ValueName: "PATH", Summary: "Select the deployment."},
		configOption())
}

func reconcileOptions() []output.HelpOption {
	return []output.HelpOption{
		{Names: []string{"--reconcile"}, Summary: "Apply safe local reconciliation."},
		{Names: []string{"--non-interactive"}, Summary: "Disable confirmation prompts."},
		{Names: []string{"--yes"}, Summary: "Approve reconciliation with --non-interactive."},
	}
}
