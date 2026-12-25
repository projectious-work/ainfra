package run

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/projectious-work/ainfra/internal/security"
)

const (
	handoverDirectory = "handover"
	handoverStaging   = ".handover.staging"
	maxHandoverFile   = 16 << 20

	// EvidenceManifest is the retained list of evidence digests.
	EvidenceManifest = "evidence.sha256"
)

// BuildEvidenceManifest lists the digest of every regular file of a run in
// the format of sha256sum. The engine workspace, the handover itself, and
// temporary files are not evidence.
func BuildEvidenceManifest(root string) ([]byte, int, error) {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = directory.Close() }()
	var names []string
	err = fs.WalkDir(directory.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == "." {
			return nil
		}
		if strings.HasPrefix(path.Base(name), ".") || name == "workspace" || name == handoverDirectory {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if strings.ContainsFunc(name, unicode.IsControl) || strings.Contains(name, `\`) {
			return errors.New("run evidence has a file name that a manifest cannot represent")
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("run evidence contains the symbolic link %q", name)
		case entry.Type().IsRegular():
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	// WalkDir sorts each directory on its own; the manifest sorts whole paths.
	slices.Sort(names)
	var manifest strings.Builder
	for _, name := range names {
		digest, err := digestIn(directory, name)
		if err != nil {
			return nil, 0, err
		}
		_, _ = fmt.Fprintf(&manifest, "%s  %s\n", digest, name)
	}
	return []byte(manifest.String()), len(names), nil
}

func digestIn(directory *os.Root, name string) (string, error) {
	file, err := directory.Open(name)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// RetainHandover stores the documents of the first export. They appear
// together or not at all.
func RetainHandover(root string, documents map[string][]byte) error {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = directory.Close() }()
	// An interrupted export leaves only this private staging directory.
	if err := directory.RemoveAll(handoverStaging); err != nil {
		return err
	}
	if err := directory.Mkdir(handoverStaging, 0o700); err != nil {
		return err
	}
	for name, contents := range documents {
		if err := WritePrivateFile(filepath.Join(root, handoverStaging), name, contents); err != nil {
			return errors.Join(err, directory.RemoveAll(handoverStaging))
		}
	}
	if err := directory.Rename(handoverStaging, handoverDirectory); err != nil {
		return errors.Join(err, directory.RemoveAll(handoverStaging))
	}
	return nil
}

// WritePrivateFile durably creates one new owner-only file.
func WritePrivateFile(root, name string, contents []byte) error {
	file, err := security.CreatePrivateFile(root, name)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(contents)
	return errors.Join(writeErr, file.Sync(), file.Close())
}

// ReadHandover returns the retained documents, or nil before the first export.
func ReadHandover(root string, names ...string) (map[string][]byte, error) {
	run, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = run.Close() }()
	information, err := run.Lstat(handoverDirectory)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !information.IsDir() || information.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("the retained handover is not a private directory")
	}
	documents := make(map[string][]byte, len(names))
	for _, name := range names {
		file := path.Join(handoverDirectory, name)
		information, err := run.Lstat(file)
		if err != nil {
			return nil, fmt.Errorf("the retained handover lacks %s", name)
		}
		if !information.Mode().IsRegular() || information.Mode().Perm()&0o077 != 0 ||
			information.Size() > maxHandoverFile {
			return nil, fmt.Errorf("the retained %s is not a private regular file", name)
		}
		if documents[name], err = run.ReadFile(file); err != nil {
			return nil, err
		}
	}
	return documents, nil
}
