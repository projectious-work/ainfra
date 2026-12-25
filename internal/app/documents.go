package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/projectious-work/ainfra/internal/credential"
	runstate "github.com/projectious-work/ainfra/internal/run"
)

const (
	documentFileLimit = 16 << 20
	policyFileLimit   = 1 << 20
)

// errDestination marks a destination that cannot become a new directory.
var errDestination = errors.New("the destination cannot be created")

// documentFile is one file of an exchanged directory.
type documentFile struct {
	name     string
	contents *[]byte
	optional bool
}

// newDirectory resolves the path of a directory that must not exist yet.
func newDirectory(directory, working string) (string, error) {
	path := absolutePath(directory, working)
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", errors.New("the parent of the destination does not exist")
	}
	destination := filepath.Join(parent, filepath.Base(path))
	if _, err := os.Lstat(destination); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("the destination already exists or cannot be inspected")
	}
	return destination, nil
}

// writeDirectory makes the complete directory visible in one step. It calls
// prepare, which can still set contents, once the parent proved to be writable.
func writeDirectory(destination, prefix string, files []documentFile, prepare func() error) (err error) {
	staging, err := os.MkdirTemp(filepath.Dir(destination), prefix)
	if err != nil {
		return fmt.Errorf("%w: its parent is not a writable directory", errDestination)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(staging))
		}
	}()
	if prepare != nil {
		if err := prepare(); err != nil {
			return err
		}
	}
	for _, file := range files {
		if *file.contents == nil {
			continue
		}
		if err := runstate.WritePrivateFile(staging, file.name, *file.contents); err != nil {
			return fmt.Errorf("write %s: %w", file.name, err)
		}
	}
	if err := os.Rename(staging, destination); err != nil {
		return errDestination
	}
	return nil
}

// readTrustedPolicy reads the policy of a consumer. It must not come from the
// directory that it judges.
func readTrustedPolicy(path, directory string) ([]byte, error) {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, errors.New("the policy file does not exist")
	}
	if credential.Within(directory, canonical) || credential.Within(directory, path) {
		return nil, errors.New("the policy must not come from the directory that it judges")
	}
	contents, err := credential.ReadTrustedFile(canonical, policyFileLimit)
	if err != nil {
		return nil, errors.New("the policy must be a readable regular file of the current user or root that nobody else can write")
	}
	return contents, nil
}

func readDocument(root *os.Root, name string) ([]byte, error) {
	listed, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !listed.Mode().IsRegular() || listed.Size() > documentFileLimit {
		return nil, errors.New("unsupported file")
	}
	// The mode keeps a pipe that replaced the file from blocking.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(listed, opened) {
		return nil, errors.Join(errors.New("the file changed"), file.Close())
	}
	contents := make([]byte, opened.Size())
	_, readErr := io.ReadFull(file, contents)
	return contents, errors.Join(readErr, file.Close())
}
