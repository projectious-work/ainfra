// Command ainfra provides the ainfra command-line interface.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/projectious-work/ainfra/internal/app"
	"github.com/projectious-work/ainfra/internal/command"
	"github.com/projectious-work/ainfra/internal/config"
	"github.com/projectious-work/ainfra/internal/initialize"
	operational "github.com/projectious-work/ainfra/internal/logging"
	"github.com/projectious-work/ainfra/internal/mcpserver"
	"github.com/projectious-work/ainfra/internal/output"
	"github.com/projectious-work/ainfra/internal/security"
)

const (
	developmentVersion = "0.0.0-dev"
	unknownCommit      = "unknown"
	reproducibleEpoch  = "1970-01-01T00:00:00Z"
)

var injectedVersion string

func main() { //nolint:funlen // Predates the limit; split it with its next change.
	build := readBuild()
	streams := command.IO{
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
		IsTerminal: isTerminal(os.Stdout),
	}
	logger, closeLogger, err := hostOperationalLogger(os.Args[1:], os.Stderr)
	var invocation *invocationError
	if errors.As(err, &invocation) {
		os.Exit(int(command.RefuseInvocation(os.Args[1:], invocation.Error(), streams)))
	}
	if err != nil {
		_, _ = os.Stderr.WriteString("AINFRA-E0003: initialize operational logging: " + err.Error() + "\n")
		os.Exit(int(command.ExitOperationFailed))
	}
	// A first signal lets a running operation record its outcome and remove its
	// credentials. A second one ends the process at once.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	context.AfterFunc(ctx, stop)
	redactor := &security.Redactor{}
	code := command.Run(os.Args[1:], command.Options{
		Context:      ctx,
		Redactor:     redactor,
		Build:        build,
		Operational:  logger,
		Initialize:   initialize.Create,
		SchemaExport: app.ExportSchemas,
		TemplateLock: func(request app.TemplateLockRequest) (output.Template, error) {
			options, err := app.HostTemplateLockOptions()
			if err != nil {
				return output.Template{}, err
			}
			return app.TemplateLock(ctx, request, options)
		},
		TemplateUpdate: func(request app.TemplateLockRequest) (output.Template, error) {
			options, err := app.HostTemplateLockOptions()
			if err != nil {
				return output.Template{}, err
			}
			return app.TemplateUpdate(ctx, request, options)
		},
		TemplateMigrate: func(request app.TemplateMigrateRequest) (output.Template, error) {
			options, err := app.HostTemplateLockOptions()
			if err != nil {
				return output.Template{}, err
			}
			return app.TemplateMigrate(request, options)
		},
		Plan: func(request app.PlanRequest) (output.Plan, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Plan{}, err
			}
			return app.Plan(ctx, request, options)
		},
		Apply: func(request app.ApplyRequest) (output.Execution, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Execution{}, err
			}
			return app.Apply(ctx, request, options)
		},
		Destroy: func(request app.DestroyRequest) (output.Execution, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Execution{}, err
			}
			return app.Destroy(ctx, request, options)
		},
		Logs: func(request app.EvidenceRequest) (output.Logs, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Logs{}, err
			}
			return app.Logs(request, options)
		},
		Status: func(request app.EvidenceRequest) (output.Status, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Status{}, err
			}
			return app.Status(request, options)
		},
		Output: func(request app.ArtifactRequest) (output.Artifact, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Artifact{}, err
			}
			return app.CollectOutput(ctx, request, options)
		},
		TargetExport: func(request app.TargetExportRequest) (output.TargetExport, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.TargetExport{}, err
			}
			return app.ExportTarget(ctx, request, options)
		},
		CatalogBuild: func(request app.CatalogBuildRequest) (output.CatalogBuild, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.CatalogBuild{}, err
			}
			return app.BuildCatalog(ctx, request, options)
		},
		CatalogVerify: func(request app.CatalogVerifyRequest) (output.CatalogVerification, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.CatalogVerification{}, err
			}
			return app.VerifyCatalog(request, options)
		},
		TargetVerify: func(request app.TargetVerifyRequest) (output.TargetVerification, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.TargetVerification{}, err
			}
			return app.VerifyTarget(request, options)
		},
		EvidenceExport: func(request app.EvidenceExportRequest) (output.EvidenceExport, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.EvidenceExport{}, err
			}
			return app.ExportEvidence(ctx, request, options)
		},
		EvidenceVerify: func(request app.EvidenceVerifyRequest) (output.EvidenceVerification, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.EvidenceVerification{}, err
			}
			return app.VerifyEvidence(request, options)
		},
		Inventory: func(request app.ArtifactRequest) (output.Artifact, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Artifact{}, err
			}
			return app.GenerateInventory(ctx, request, options)
		},
		Configure: func(request app.ConfigureRequest) (output.Execution, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Execution{}, err
			}
			return app.Configure(ctx, request, options)
		},
		Deploy: func(request app.DeployRequest) (output.Execution, error) {
			options, err := hostPlanOptions(redactor)
			if err != nil {
				return output.Execution{}, err
			}
			return app.Deploy(ctx, request, options)
		},
		MCPServe: func(ctx context.Context, request app.MCPServeRequest) error {
			return mcpserver.Serve(ctx, request, mcpserver.Options{Build: build,
				Operational: logger,
				Prepare: func(ctx context.Context, request app.MCPServeRequest) (app.MCPServeSession, error) {
					var authorization app.MCPAuthorizationProvider
					if request.AuthorizationTrust != "" {
						trustPath, err := filepath.Abs(request.AuthorizationTrust)
						if err != nil {
							return app.MCPServeSession{}, fmt.Errorf("resolve MCP authorization trust path: %w", err)
						}
						authorization, err = app.LoadMCPAuthorizationTrust(trustPath)
						if err != nil {
							return app.MCPServeSession{}, err
						}
					}
					planOptions, err := hostPlanOptions(redactor)
					if err != nil {
						return app.MCPServeSession{}, err
					}
					templateOptions, err := app.HostTemplateLockOptions()
					if err != nil {
						return app.MCPServeSession{}, err
					}
					doctorOptions, err := app.HostDoctorEnvironmentOptions()
					if err != nil {
						return app.MCPServeSession{}, err
					}
					return app.PrepareMCPServe(ctx, request,
						app.MCPServeOptions{Plan: planOptions, Template: templateOptions,
							Doctor:        doctorOptions,
							Authorization: authorization})
				},
				Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr})
		},
		DoctorEnvironment: func(
			request app.DoctorEnvironmentRequest,
		) (app.DoctorEnvironmentResponse, error) {
			options, err := app.HostDoctorEnvironmentOptions()
			if err != nil {
				return app.DoctorEnvironmentResponse{}, err
			}
			return app.DoctorEnvironment(ctx, request, options)
		},
		DoctorDeployment: func(
			request app.DoctorDeploymentRequest,
		) (app.DoctorEnvironmentResponse, error) {
			options, err := app.HostDoctorEnvironmentOptions()
			if err != nil {
				return app.DoctorEnvironmentResponse{}, err
			}
			return app.DoctorDeployment(ctx, request, options)
		},
		DoctorTemplate: func(
			request app.DoctorTemplateRequest,
		) (app.DoctorEnvironmentResponse, error) {
			options, err := app.HostDoctorEnvironmentOptions()
			if err != nil {
				return app.DoctorEnvironmentResponse{}, err
			}
			return app.DoctorTemplate(ctx, request, options)
		},
		DoctorRun: func(
			request app.DoctorRunRequest,
		) (app.DoctorEnvironmentResponse, error) {
			options, err := app.HostDoctorEnvironmentOptions()
			if err != nil {
				return app.DoctorEnvironmentResponse{}, err
			}
			return app.DoctorRun(request, options)
		},
		DoctorAll: func(
			request app.DoctorAllRequest,
		) (app.DoctorEnvironmentResponse, error) {
			options, err := app.HostDoctorEnvironmentOptions()
			if err != nil {
				return app.DoctorEnvironmentResponse{}, err
			}
			return app.DoctorAll(ctx, request, options)
		},
		IO: streams,
	})
	if err := closeLogger(); err != nil && code == command.ExitSuccess {
		_, _ = os.Stderr.WriteString("AINFRA-E0003: close operational logging: " + err.Error() + "\n")
		code = command.ExitOperationFailed
	}
	os.Exit(int(code))
}

func hostPlanOptions(redactor *security.Redactor) (app.PlanHostOptions, error) {
	options, err := app.HostPlanOptions()
	options.Redactor = redactor
	options.AinfraVersion = readBuild().Version
	return options, err
}

// invocationError reports a malformed global logging option.
type invocationError struct{ reason string }

func (invalid *invocationError) Error() string { return invalid.reason }

// hostOperationalLogger returns no logger for help, which must work without
// configuration and without side effects.
func hostOperationalLogger(arguments []string, stderr io.Writer) (*operational.Logger, func() error, error) {
	environment := make(map[string]string)
	for _, entry := range os.Environ() {
		if name, value, found := strings.Cut(entry, "="); found {
			environment[name] = value
		}
	}
	if err := applyLoggingFlags(arguments, environment); err != nil {
		return nil, nil, err
	}
	if command.HelpRequested(arguments) {
		return nil, func() error { return nil }, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, nil, err
	}
	explicit := os.Getenv("AINFRA_CONFIG")
	for index, argument := range arguments {
		if argument == "--" {
			break
		}
		if argument == "--config" && index+1 < len(arguments) {
			explicit = arguments[index+1]
		}
		if value, found := strings.CutPrefix(argument, "--config="); found {
			explicit = value
		}
	}
	if explicit != "" && !filepath.IsAbs(explicit) {
		working, workingErr := os.Getwd()
		if workingErr != nil {
			return nil, nil, workingErr
		}
		explicit = filepath.Join(working, explicit)
	}
	files, err := config.Files(config.LocationOptions{GOOS: runtime.GOOS,
		HomeDirectory: home, XDGConfigHome: os.Getenv("XDG_CONFIG_HOME"), ExplicitPath: explicit})
	if err != nil {
		return nil, nil, err
	}
	effective, err := config.Resolve(config.ResolveOptions{Defaults: config.Defaults(
		filepath.Join(cache, "ainfra"), filepath.Join(cache, "ainfra", "runs")),
		Files: files, Environment: environment})
	if err != nil {
		return nil, nil, err
	}
	// Structured command output owns both process streams. Keep the default
	// operational stderr sink from contaminating its machine-readable contract;
	// explicitly configured file and syslog sinks remain active.
	if structuredOutput(arguments) {
		stderr = io.Discard
	}
	logger, closeLogger, err := operational.Build(effective.Settings.Logging, stderr)
	return &logger, closeLogger, err
}

func structuredOutput(arguments []string) bool {
	for index, argument := range arguments {
		if argument == "--format" && index+1 < len(arguments) {
			if arguments[index+1] == "json" || arguments[index+1] == "yaml" {
				return true
			}
			continue
		}
		if value, found := strings.CutPrefix(argument, "--format="); found {
			if value == "json" || value == "yaml" {
				return true
			}
		}
	}
	return false
}

func applyLoggingFlags(arguments []string, environment map[string]string) error {
	verbosity, explicitLevel := 0, ""
	for index := 0; index < len(arguments) && arguments[index] != "--"; index++ {
		name, value, attached := strings.Cut(arguments[index], "=")
		switch name {
		case "-v", "-vv", "-vvv", "-vvvv":
			if !attached {
				verbosity += len(name) - 1
			}
		case "--syslog":
			if !attached {
				environment["AINFRA_LOG_SYSLOG"] = "true"
			}
		case "--log-level", "--log-format", "--log-file":
			if !attached {
				if index+1 >= len(arguments) {
					return &invocationError{name + " requires a value"}
				}
				index++
				value = arguments[index]
			}
			switch name {
			case "--log-level":
				if !slices.Contains([]string{"error", "warn", "info", "debug", "trace"}, value) {
					return &invocationError{fmt.Sprintf("invalid --log-level %q", value)}
				}
				explicitLevel = value
			case "--log-format":
				if value != "text" && value != "json" {
					return &invocationError{fmt.Sprintf("invalid --log-format %q", value)}
				}
				environment["AINFRA_LOG_FORMAT"] = value
			case "--log-file":
				environment["AINFRA_LOG_FILE"] = value
			}
		}
	}
	if verbosity > 3 {
		return &invocationError{"verbosity may not exceed -vvv"}
	}
	if verbosity > 0 && explicitLevel != "" {
		return &invocationError{"-v and --log-level are mutually exclusive"}
	}
	if explicitLevel != "" {
		environment["AINFRA_LOG_LEVEL"] = explicitLevel
	} else if verbosity > 0 {
		environment["AINFRA_LOG_LEVEL"] = []string{"", "info", "debug", "trace"}[verbosity]
	}
	return nil
}

func readBuild() app.Build {
	build := app.Build{
		Version: developmentVersion,
		Commit:  unknownCommit,
		BuiltAt: reproducibleEpoch,
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return build
	}
	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		build.Version = info.Main.Version
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			build.Commit = setting.Value
		case "vcs.time":
			if _, err := time.Parse(time.RFC3339, setting.Value); err == nil {
				build.BuiltAt = setting.Value
			}
		}
	}
	if injectedVersion != "" {
		build.Version = injectedVersion
	}
	return build
}

func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	return os.Getenv("TERM") != "" && os.Getenv("TERM") != "dumb"
}
