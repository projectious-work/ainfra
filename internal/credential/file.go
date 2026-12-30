package credential

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

const (
	maximumTokenFile = 64 << 10
	maximumCAFile    = 1 << 20
	maximumSOPSFile  = 8 << 20
)

var (
	errFileUnavailable = errors.New("a file of the profile is missing or cannot be read")
	errFileUnsafe      = errors.New("a file of the profile has an unsafe owner, type, size, or permission")
)

// readFile opens a profile file once and applies every rule to the open file,
// so that a later exchange of the path has no effect.
func readFile(path string, limit int64, private bool) ([]byte, error) {
	file, err := openFile(path, limit, private)
	if err != nil {
		return nil, err
	}
	contents, readErr := io.ReadAll(io.LimitReader(file, limit+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, errFileUnavailable
	}
	if int64(len(contents)) > limit {
		return nil, errFileUnsafe
	}
	return contents, nil
}

func openFile(path string, limit int64, private bool) (*os.File, error) {
	// #nosec G304 -- the operator configuration names this path. Non-blocking
	// mode keeps a named pipe from stopping the process before its type is
	// refused.
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errFileUnavailable
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, errFileUnavailable
	}
	mode := info.Mode()
	if !mode.IsRegular() || !trustedOwner(info) || mode.Perm()&0o022 != 0 ||
		private && mode.Perm()&0o004 != 0 || info.Size() > limit {
		_ = file.Close()
		return nil, errFileUnsafe
	}
	return file, nil
}

func trustedOwner(info os.FileInfo) bool {
	status, ok := info.Sys().(*syscall.Stat_t)
	return ok && (status.Uid == 0 || int(status.Uid) == os.Geteuid())
}

// fileFailure maps a file problem to its one diagnostic code.
func fileFailure(profile string, err error) error {
	switch {
	case errors.Is(err, errFileUnsafe):
		return fail(CodeUntrusted, "credential profile %q: %s", profile, err)
	default:
		return acquisition(profile, err)
	}
}

// CheckProfileSource verifies that a configuration file with profiles is
// outside every repository-controlled root and that only the current user or
// root can change or replace it.
func CheckProfileSource(path string, untrustedRoots ...string) error {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fail(CodeUntrusted, "the configuration file with credential profiles cannot be inspected")
	}
	for _, root := range untrustedRoots {
		if within(root, canonical) {
			return fail(CodeUntrusted,
				"credential profiles must not come from the deployment or the template source")
		}
	}
	for _, candidate := range []string{canonical, filepath.Dir(canonical)} {
		info, err := os.Stat(candidate)
		if err != nil {
			return fail(CodeUntrusted, "the configuration file with credential profiles cannot be inspected")
		}
		if !trustedOwner(info) {
			return fail(CodeUntrusted,
				"the configuration file with credential profiles and its directory must belong to the current user or root")
		}
		if info.Mode().Perm()&0o022 != 0 {
			return fail(CodeUntrusted,
				"the configuration file with credential profiles and its directory must not be writable by group or others")
		}
	}
	return nil
}

func within(root, path string) bool {
	if root == "" {
		return false
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		canonical = filepath.Clean(root)
	}
	relative, err := filepath.Rel(canonical, path)
	return err == nil && relative != ".." && !filepath.IsAbs(relative) &&
		(len(relative) < 3 || relative[:3] != "../")
}

// ErrProjectSigning refuses a signing profile in the configuration of a project.
func ErrProjectSigning() error {
	return fail(CodeUntrusted, "the signing profile must not come from the project configuration")
}

// ErrProjectProfiles refuses profiles in the configuration of a project.
func ErrProjectProfiles() error {
	return fail(CodeUntrusted, "credential profiles must not come from the project configuration")
}

var errStaleRemoval = fmt.Errorf("a stale credential directory could not be removed")

// ReadTrustedFile reads a file that only the current user or root can change.
// The path may be a symbolic link.
func ReadTrustedFile(path string, limit int64) ([]byte, error) { return readFile(path, limit, false) }

// Within reports whether the canonical path lies in the root.
func Within(root, path string) bool { return within(root, path) }
