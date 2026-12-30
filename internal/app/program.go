package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"sync"

	runstate "github.com/projectious-work/ainfra/internal/run"
)

// programDigest reads the running program once. On Linux the kernel keeps its
// bytes available even after an update replaced the file.
var programDigest = sync.OnceValues(func() (string, error) {
	path := "/proc/self/exe"
	if runtime.GOOS != "linux" {
		var err error
		if path, err = os.Executable(); err != nil {
			return "", err
		}
	}
	file, err := os.Open(path) // #nosec G304 -- the path of the running program.
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
})

func runningProgram(version string) (runstate.ToolIdentity, error) {
	if version == "" {
		return runstate.ToolIdentity{}, nil
	}
	digest, err := programDigest()
	if err != nil {
		return runstate.ToolIdentity{}, fmt.Errorf("identify the running ainfra program: %w", err)
	}
	return runstate.ToolIdentity{Version: version, ExecutableDigest: digest}, nil
}
