package policy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/projectious-work/ainfra/internal/credential"
	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/security"
)

const (
	maximumOutput  = 1 << 20
	maximumExcerpt = 500
	maximumStderr  = 64 << 10
	// EvidenceFile is the private run evidence of all checks that ran.
	EvidenceFile = "policy.jsonl"
)

// environment is what a program needs to start and to find its own settings.
var environment = []string{"HOME", "PATH", "SSL_CERT_DIR", "SSL_CERT_FILE"}

// Gate supplies the trusted facts for one decision.
type Gate struct {
	Checks Checks
	// UntrustedRoots are the deployment and a local template source.
	UntrustedRoots []string
	// RunRoot receives the evidence.
	RunRoot string
	// Parent is the environment of ainfra.
	Parent []string
	// Redactor removes the credentials that ainfra knows.
	Redactor *security.Redactor
	Now      func() time.Time
}

type evidence struct {
	SchemaVersion    int          `json:"schemaVersion"`
	Gate             string       `json:"gate"`
	Check            string       `json:"check"`
	StartedAt        string       `json:"startedAt"`
	FinishedAt       string       `json:"finishedAt"`
	Outcome          string       `json:"outcome"`
	InputDigest      string       `json:"inputDigest"`
	ExecutableDigest string       `json:"executableDigest"`
	Files            []policyFile `json:"files"`
	Violations       []Violation  `json:"violations"`
}

type policyFile struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
}

type trustedCheck struct {
	Check
	executable security.Executable
	files      []policyFile
}

// Evaluate asks every check of the gate and returns nil only when all of them
// allowed the operation. It needs no call when At returns no check.
func (gate Gate) Evaluate(ctx context.Context, input Input) error {
	input.SchemaVersion = 1
	document, err := json.Marshal(input)
	if err != nil {
		return fail(CodeFailed, "the input of the policy checks cannot be created")
	}
	checks, err := gate.verifyAll(input.Gate)
	if err != nil {
		return err
	}
	child, err := security.BuildEnvironment(gate.Parent, environment, nil)
	if err != nil {
		return fail(CodeFailed, "the environment of the policy checks cannot be created: %s", err)
	}
	var failures []error
	for _, check := range checks {
		started := gate.now()
		violations, err := check.run(ctx, document, child, gate.redact)
		if ctx.Err() != nil {
			return fail(CodeFailed, "the policy checks for %s were interrupted", input.Gate)
		}
		outcome := "allow"
		switch {
		case err != nil:
			outcome = "failed"
			failures = append(failures, fail(CodeFailed, "policy check %q gave no valid decision for %s: %s",
				check.Name, input.Gate, err))
		case len(violations) > 0:
			outcome = "deny"
			for index, violation := range violations {
				violation.Message = gate.redact(violation.Message)
				violations[index] = violation
				failures = append(failures, fail(CodeDenied, "policy check %q denied %s: %s: %s",
					check.Name, input.Gate, violation.Rule, violation.Message))
			}
		}
		if err := gate.record(evidence{SchemaVersion: 1, Gate: input.Gate, Check: check.Name,
			StartedAt: timestamp(started), FinishedAt: timestamp(gate.now()), Outcome: outcome,
			InputDigest: digest(document), ExecutableDigest: check.executable.Digest(),
			Files: check.files, Violations: append([]Violation{}, violations...)}); err != nil {
			failures = append(failures, fail(CodeFailed, "the decision of policy check %q cannot be recorded", check.Name))
		}
	}
	return errors.Join(failures...)
}

// verifyAll reports every file that must not decide about trust. No program
// starts unless all of them are accepted.
func (gate Gate) verifyAll(name string) ([]trustedCheck, error) {
	var failures []error
	for _, source := range gate.Checks.Sources {
		if gate.trusted(source) != nil {
			failures = append(failures, fail(CodeUntrusted, "the configuration file with policy checks %s", untrustedReason))
		}
	}
	var checks []trustedCheck
	for _, check := range gate.Checks.At(name) {
		verified, err := gate.verify(check)
		failures = append(failures, err)
		checks = append(checks, verified)
	}
	return checks, errors.Join(failures...)
}

// redact also covers common credential shapes that ainfra does not know.
func (gate Gate) redact(text string) string {
	return security.RedactString(gate.Redactor.String(text), nil)
}

func (gate Gate) now() time.Time {
	if gate.Now != nil {
		return gate.Now()
	}
	return time.Now()
}

func timestamp(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

func digest(contents []byte) string {
	sum := sha256.Sum256(contents)
	return "sha256:" + hex.EncodeToString(sum[:])
}

const untrustedReason = "is missing, lies in the deployment or the template source, " +
	"belongs to another user, or can be changed by group or others"

// trusted applies the rules for files that decide about trust.
func (gate Gate) trusted(path string) error {
	if err := gate.outside(path); err != nil {
		return err
	}
	if err := credential.CheckProfileSource(path, gate.UntrustedRoots...); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err == nil && !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	return err
}

// outside follows every symbolic link on the way to a file. A link that a
// project controls could otherwise select another trusted file.
func (gate Gate) outside(path string) error {
	const maximumLinks = 40
	current := string(filepath.Separator)
	rest := strings.Split(filepath.Clean(path), string(filepath.Separator))
	for links := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		if name == "" || name == "." {
			continue
		}
		if name == ".." {
			current = filepath.Dir(current)
			continue
		}
		next := filepath.Join(current, name)
		for _, root := range gate.UntrustedRoots {
			if credential.Within(root, next) {
				return errors.New("the path leads through an untrusted directory")
			}
		}
		info, err := os.Lstat(next)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			current = next
			continue
		}
		if links++; links > maximumLinks {
			return errors.New("the path has too many symbolic links")
		}
		target, err := os.Readlink(next)
		if err != nil {
			return err
		}
		if filepath.IsAbs(target) {
			current = string(filepath.Separator)
		}
		rest = append(strings.Split(target, string(filepath.Separator)), rest...)
	}
	return nil
}

// namesUntrusted reports an argument with a path that a project controls.
func (gate Gate) namesUntrusted(argument string) bool {
	for _, root := range gate.UntrustedRoots {
		candidates := []string{filepath.Clean(root)}
		if canonical, err := filepath.EvalSymlinks(root); err == nil {
			candidates = append(candidates, canonical)
		}
		for _, candidate := range candidates {
			for rest := argument; ; {
				_, after, found := strings.Cut(rest, candidate)
				if !found {
					break
				}
				if after == "" || !strings.ContainsRune(pathCharacters, rune(after[0])) {
					return true
				}
				rest = after
			}
		}
	}
	return false
}

// pathCharacters continue a name, so that /srv/app-rules is not in /srv/app.
const pathCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-"

func (gate Gate) verify(check Check) (trustedCheck, error) {
	if err := gate.trusted(check.Executable); err != nil {
		return trustedCheck{}, fail(CodeUntrusted, "the program of policy check %q %s", check.Name, untrustedReason)
	}
	executable, err := security.ResolveExecutable(check.Executable)
	if err != nil {
		return trustedCheck{}, fail(CodeUntrusted, "the program of policy check %q cannot be used: %s", check.Name, err)
	}
	if slices.ContainsFunc(check.Arguments, gate.namesUntrusted) {
		return trustedCheck{}, fail(CodeUntrusted,
			"an argument of policy check %q names a path in the deployment or the template source", check.Name)
	}
	verified := trustedCheck{Check: check, executable: executable, files: []policyFile{}}
	for _, path := range check.Files {
		if err := gate.trusted(path); err != nil {
			return trustedCheck{}, fail(CodeUntrusted, "a policy file of policy check %q %s", check.Name, untrustedReason)
		}
		sum, err := digestFile(path)
		if err != nil {
			return trustedCheck{}, fail(CodeUntrusted, "a policy file of policy check %q cannot be read", check.Name)
		}
		verified.files = append(verified.files, policyFile{Path: path, Digest: sum})
	}
	return verified, nil
}

func digestFile(path string) (string, error) {
	file, err := os.Open(path) // #nosec G304 -- the operator configuration names this verified file.
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}

func (check trustedCheck) run(ctx context.Context, document []byte, child security.Environment,
	redact func(string) string,
) (violations []Violation, err error) {
	directory, err := os.MkdirTemp("", "ainfra-policy-")
	if err != nil {
		return nil, errors.New("its working directory cannot be created")
	}
	defer func() {
		if removeErr := os.RemoveAll(directory); removeErr != nil && err == nil {
			violations, err = nil, errors.New("its working directory cannot be removed")
		}
	}()
	if directory, err = filepath.EvalSymlinks(directory); err != nil {
		return nil, errors.New("its working directory cannot be inspected")
	}
	limited, cancel := context.WithTimeout(ctx, check.Timeout)
	defer cancel()
	// A program that exceeds the limit is ended instead of being read further.
	stdout := &limitedBuffer{limit: maximumOutput, exceeded: cancel}
	stderr := &excerpt{redact: redact}
	result, err := childexec.Runner{}.Run(limited, childexec.Request{Executable: check.executable,
		Args: check.Arguments, WorkingRoot: directory, WorkingDir: ".", Environment: child,
		Stdin: bytes.NewReader(document), IO: childexec.IOPolicy{RawStdout: stdout, Stderr: stderr}})
	switch {
	case stdout.full:
		return nil, errors.New("its output exceeds 1 MiB")
	case errors.Is(limited.Err(), context.DeadlineExceeded):
		return nil, errors.New("it did not finish within " + seconds(check.Timeout))
	case !result.Started:
		return nil, errors.New("it could not be started")
	case result.Signalled:
		return nil, errors.New("it was ended by a signal" + stderr.suffix())
	case result.ExitCode != 0:
		return nil, fmt.Errorf("it exited with status %d%s", result.ExitCode, stderr.suffix())
	case err != nil:
		return nil, errors.New("it could not be observed until its end")
	}
	violations, err = parseDecision(stdout.Bytes())
	if err != nil {
		return nil, fmt.Errorf("%w%s", err, stderr.suffix())
	}
	return violations, nil
}

type limitedBuffer struct {
	bytes.Buffer
	limit    int
	full     bool
	exceeded func()
}

func (buffer *limitedBuffer) Write(contents []byte) (int, error) {
	if buffer.full || buffer.Len()+len(contents) > buffer.limit {
		buffer.full = true
		buffer.exceeded()
		return len(contents), nil
	}
	return buffer.Buffer.Write(contents)
}

// excerpt keeps the start of standard error as one safe line.
type excerpt struct {
	text   []byte
	redact func(string) string
}

func (value *excerpt) Write(contents []byte) (int, error) {
	if missing := maximumStderr - len(value.text); missing > 0 {
		value.text = append(value.text, contents[:min(missing, len(contents))]...)
	}
	return len(contents), nil
}

func (value *excerpt) suffix() string {
	text := strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value.redact(strings.ToValidUTF8(string(value.text), "?")))
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return ""
	}
	return " (" + string(runes[:min(len(runes), maximumExcerpt)]) + ")"
}

func (gate Gate) record(value evidence) error {
	contents, err := json.Marshal(value)
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(gate.RunRoot)
	if err != nil {
		return err
	}
	file, err := root.OpenFile(EvidenceFile, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err := errors.Join(err, root.Close()); err != nil {
		if file != nil {
			_ = file.Close()
		}
		return err
	}
	_, writeErr := file.Write(append(contents, '\n'))
	return errors.Join(writeErr, file.Sync(), file.Close())
}
