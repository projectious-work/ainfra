package exec_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/security"
)

func TestRunnerPreservesArgumentsAndRedacts(t *testing.T) {
	executable, err := security.ResolveExecutable(mustExecutable(t))
	if err != nil {
		t.Fatalf("ResolveExecutable: %v", err)
	}
	environment, err := security.BuildEnvironment(nil, nil, map[string]string{
		"AINFRA_TEST_HELPER": "echo",
	})
	if err != nil {
		t.Fatalf("BuildEnvironment: %v", err)
	}
	var stdout bytes.Buffer
	var rawStdout bytes.Buffer
	result, err := (childexec.Runner{}).Run(context.Background(), childexec.Request{
		Executable:      executable,
		Args:            []string{"-test.run=TestHelperProcess", "--", "; touch /tmp/not-run", "secret"},
		WorkingRoot:     t.TempDir(),
		WorkingDir:      ".",
		Environment:     environment,
		IO:              childexec.IOPolicy{Stdout: &stdout, RawStdout: &rawStdout},
		SensitiveValues: []string{"secret"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.ExitCode != 0 {
		t.Fatalf("exit = %d", result.ExitCode)
	}
	if !strings.Contains(stdout.String(), `arg="; touch /tmp/not-run"`) {
		t.Errorf("argument boundary lost: %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "secret") || !strings.Contains(stdout.String(), "<redacted>") {
		t.Errorf("sensitive output not redacted: %q", stdout.String())
	}
	if !strings.Contains(rawStdout.String(), "secret") || strings.Contains(rawStdout.String(), "<redacted>") {
		t.Errorf("raw output was not preserved before redaction: %q", rawStdout.String())
	}
}

func TestRunnerCancellation(t *testing.T) {
	executable, err := security.ResolveExecutable(mustExecutable(t))
	if err != nil {
		t.Fatal(err)
	}
	environment, err := security.BuildEnvironment(nil, nil, map[string]string{
		"AINFRA_TEST_HELPER": "wait",
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := (childexec.Runner{CancellationGrace: 100 * time.Millisecond}).Run(ctx, childexec.Request{
		Executable:  executable,
		Args:        []string{"-test.run=TestHelperProcess"},
		WorkingRoot: t.TempDir(),
		WorkingDir:  ".",
		Environment: environment,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !result.Cancelled {
		t.Error("cancelled result not reported")
	}
}

func TestRunnerSerializesOneWriterForBothStreams(t *testing.T) {
	t.Parallel()
	executable, err := security.ResolveExecutable(mustExecutable(t))
	if err != nil {
		t.Fatal(err)
	}
	// Without GOCOVERDIR, a helper built for coverage adds a warning to stderr.
	environment, err := security.BuildEnvironment(nil, nil, map[string]string{
		"AINFRA_TEST_HELPER": "both", "GOCOVERDIR": t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	var combined bytes.Buffer
	result, err := (childexec.Runner{}).Run(t.Context(), childexec.Request{Executable: executable,
		Args: []string{"-test.run=TestHelperProcess"}, WorkingRoot: t.TempDir(), WorkingDir: ".",
		Environment: environment, IO: childexec.IOPolicy{Stdout: &combined, Stderr: &combined}})
	if err != nil || result.ExitCode != 0 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	text := combined.String()
	if len(text) != 2*helperBytes || strings.Count(text, "o") != helperBytes || strings.Count(text, "e") != helperBytes {
		t.Errorf("the output was damaged: %d bytes, want %d", len(text), 2*helperBytes)
	}
}

// helperBytes is what the helper mode "both" writes to each stream.
const helperBytes = 1 << 20

func mustExecutable(t *testing.T) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("AINFRA_TEST_HELPER")
	if mode == "" {
		return
	}
	switch mode {
	case "echo":
		for _, argument := range os.Args {
			if argument == "--" {
				continue
			}
			if strings.HasPrefix(argument, "-test.") {
				continue
			}
			fmt.Printf("arg=%q\n", argument)
		}
	case "both":
		written := make(chan error, 2)
		for stream, character := range map[*os.File]string{os.Stdout: "o", os.Stderr: "e"} {
			go func() {
				_, err := stream.WriteString(strings.Repeat(character, helperBytes))
				written <- err
			}()
		}
		if errors.Join(<-written, <-written) != nil {
			os.Exit(2)
		}
	case "wait":
		select {}
	default:
		os.Exit(2)
	}
	os.Exit(0)
}
