package credential

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	childexec "github.com/projectious-work/ainfra/internal/exec"
	"github.com/projectious-work/ainfra/internal/security"
)

const (
	sopsTimeout       = 60 * time.Second
	sopsVersionLimit  = 10 * time.Second
	maximumSOPSOutput = 8 << 20
)

var (
	sopsEnvironment = []string{"HOME", "PATH", "GNUPGHOME", "XDG_CONFIG_HOME",
		"SSL_CERT_FILE", "SSL_CERT_DIR"}
	sopsVersionPattern = regexp.MustCompile(`\b([0-9]+)\.([0-9]+)\.([0-9]+)\b`)
)

// sopsTool is a verified sops executable.
type sopsTool struct {
	executable security.Executable
	version    string
}

func findSOPS(ctx context.Context, configured string, parent []string) (*sopsTool, error) {
	path := configured
	if path == "" {
		found, err := exec.LookPath("sops")
		if err != nil {
			return nil, fail(CodeExecutable, "sops is required and was not found")
		}
		path = found
	}
	executable, err := security.ResolveExecutable(path)
	if err != nil {
		return nil, fail(CodeExecutable, "the sops executable is missing or cannot be verified")
	}
	environment, err := security.BuildEnvironment(parent, sopsEnvironment, nil)
	if err != nil {
		return nil, fail(CodeExecutable, "the environment for sops cannot be built")
	}
	limited, cancel := context.WithTimeout(ctx, sopsVersionLimit)
	defer cancel()
	var text bytes.Buffer
	result, err := (childexec.Runner{}).Run(limited, childexec.Request{Executable: executable,
		Args:        []string{"--disable-version-check", "--version"},
		WorkingRoot: filepath.Dir(executable.Path()), WorkingDir: ".", Environment: environment,
		IO: childexec.IOPolicy{Stdout: &boundedBuffer{buffer: &text, remaining: 64 << 10}}})
	match := sopsVersionPattern.FindStringSubmatch(text.String())
	if err != nil || result.Cancelled || result.ExitCode != 0 || match == nil {
		return nil, fail(CodeExecutable, "sops did not report its version")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 3 || major == 3 && minor < 9 {
		return nil, fail(CodeExecutable, "sops %s is too old; 3.9.0 or later is required", match[0])
	}
	return &sopsTool{executable: executable, version: match[0]}, nil
}

func (tool *sopsTool) read(ctx context.Context, name string, profile Profile, parent []string) (source, error) {
	before, err := sopsDigest(profile.File)
	if err != nil {
		return source{}, fileFailure(name, err)
	}
	environment, err := security.BuildEnvironment(parent,
		append(append([]string(nil), sopsEnvironment...), profile.PassEnvironment...), nil)
	if err != nil {
		return source{}, acquisition(name, errors.New("the environment for sops cannot be built"))
	}
	limited, cancel := context.WithTimeout(ctx, sopsTimeout)
	defer cancel()
	var text bytes.Buffer
	result, err := (childexec.Runner{}).Run(limited, childexec.Request{Executable: tool.executable,
		Args:        []string{"decrypt", "--output-type", "json", profile.File},
		WorkingRoot: filepath.Dir(profile.File), WorkingDir: ".", Environment: environment,
		IO: childexec.IOPolicy{Stdout: &boundedBuffer{buffer: &text, remaining: maximumSOPSOutput}}})
	defer clear(text.Bytes())
	switch {
	case result.Cancelled && ctx.Err() == nil:
		return source{}, acquisition(name, errors.New("sops did not finish within 60 seconds"))
	case err != nil || result.Cancelled || result.ExitCode != 0:
		return source{}, acquisition(name, errors.New("sops could not decrypt the file"))
	}
	after, err := sopsDigest(profile.File)
	if err != nil {
		return source{}, fileFailure(name, err)
	}
	if before != after {
		return source{}, acquisition(name, errors.New("the encrypted file changed during decryption"))
	}
	value, err := selectKey(text.Bytes(), profile.Key)
	if err != nil {
		return source{}, acquisition(name, err)
	}
	return source{value: value, version: before, authority: map[string]any{
		"file": profile.File, "key": profile.Key,
		"executable": map[string]any{"version": tool.version, "digest": tool.executable.Digest()},
	}}, nil
}

func sopsDigest(path string) (string, error) {
	contents, err := readFile(path, maximumSOPSFile, false)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(contents)
	return "sha256:" + hex.EncodeToString(digest[:]), nil
}

func selectKey(contents []byte, key []any) (string, error) {
	var current any
	if json.Unmarshal(contents, &current) != nil {
		return "", errors.New("sops returned no JSON document")
	}
	missing := errors.New("the key does not select a string")
	for _, element := range key {
		switch selector := element.(type) {
		case string:
			members, ok := current.(map[string]any)
			if !ok {
				return "", missing
			}
			if current, ok = members[selector]; !ok {
				return "", missing
			}
		case int64:
			elements, ok := current.([]any)
			if !ok || selector >= int64(len(elements)) {
				return "", missing
			}
			current = elements[selector]
		}
	}
	value, ok := current.(string)
	if !ok {
		return "", missing
	}
	return value, nil
}

type boundedBuffer struct {
	buffer    *bytes.Buffer
	remaining int
}

func (writer *boundedBuffer) Write(contents []byte) (int, error) {
	if len(contents) > writer.remaining {
		return 0, errors.New("child output exceeds its size limit")
	}
	writer.remaining -= len(contents)
	return writer.buffer.Write(contents)
}
