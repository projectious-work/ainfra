// Package authoring confines native template and deployment authoring to one
// operator-selected workspace.
package authoring

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/projectious-work/ainfra/internal/security"
)

const (
	// Absent is the content precondition of a file that must not exist yet.
	Absent = "absent"

	maxFileBytes   = 1 << 20
	maxChangeBytes = 2 << 20
	maxChanges     = 64
	maxFiles       = 2000
	maxDepth       = 12
)

var (
	segmentPattern   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	objectPattern    = regexp.MustCompile(`^[a-z][a-z0-9-]{2,62}$`)
	digestPattern    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	credentialShapes = regexp.MustCompile(
		`-----BEGIN [A-Z ]*PRIVATE KEY-----|\bgh[pousr]_[A-Za-z0-9]{20,}|\bAKIA[0-9A-Z]{16}\b`)

	templateDirectories = []string{"ansible", "docs", "examples", "tests", "tofu"}
	templateFiles       = []string{"CHANGELOG.md", "LICENSE", "README.md", "ainfra-template.yaml"}
	hiddenFiles         = []string{".gitignore", ".terraform.lock.hcl"}
	protectedSuffixes   = []string{".key", ".p12", ".pem", ".pfx", ".tfplan"}
	protectedNames      = []string{"ainfra.config.yaml", "ainfra.lock", "credentials", "id_ecdsa", "id_ed25519", "id_rsa"}
	deploymentSuffixes  = []string{".hcl", ".md", ".tfvars", ".yaml", ".yml"}
)

// Workspace is one canonical root fixed before any request is served.
type Workspace struct{ root string }

// File identifies one authored file and its content precondition.
type File struct {
	Path   string `json:"path"`
	Digest string `json:"digest"`
	Size   int64  `json:"size"`
}

// Change replaces or creates one complete file. ExpectedDigest is the digest
// the author observed, or Absent for a new file.
type Change struct {
	Path           string
	Content        string
	ExpectedDigest string
}

// PlannedChange describes one validated change without its content.
type PlannedChange struct {
	Path           string `json:"path"`
	Action         string `json:"action"`
	ExpectedDigest string `json:"expectedDigest"`
	ContentDigest  string `json:"contentDigest"`
	Size           int    `json:"size"`
}

// Plan is the approval-bindable identity of one exact change set.
type Plan struct {
	PlanID     string          `json:"planId"`
	PlanDigest string          `json:"planDigest"`
	Changes    []PlannedChange `json:"changes"`
}

// Open validates and canonicalizes the operator-selected workspace.
func Open(directory string) (Workspace, error) {
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return Workspace{}, fmt.Errorf("resolve authoring workspace: %w", err)
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return Workspace{}, fmt.Errorf("inspect authoring workspace: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return Workspace{}, refuse(directory, "non-symlink directory required")
	}
	if info.Mode().Perm()&0o022 != 0 {
		return Workspace{}, refuse(directory, "workspace is writable by another user")
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return Workspace{}, fmt.Errorf("resolve authoring workspace: %w", err)
	}
	for _, name := range []string{"ainfra.yaml", "ainfra-template.yaml"} {
		if _, err := os.Lstat(filepath.Join(canonical, name)); err == nil {
			return Workspace{}, refuse(directory, "select the directory that contains templates/ and deployments/")
		}
	}
	return Workspace{root: canonical}, nil
}

// Root returns the canonical startup root.
func (workspace Workspace) Root() string { return workspace.root }

// List returns every authored file. Entries outside the layout, special files,
// and protected files are counted but never named.
func (workspace Workspace) List() ([]File, int, error) {
	root, err := os.OpenRoot(workspace.root)
	if err != nil {
		return nil, 0, fmt.Errorf("open authoring workspace: %w", err)
	}
	defer func() { _ = root.Close() }()
	files, omitted := []File{}, 0
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if name == "." || entry.IsDir() && visibleDirectory(name) {
			return nil
		}
		if entry.IsDir() {
			omitted++
			return fs.SkipDir
		}
		if !entry.Type().IsRegular() || validatePath(name) != nil {
			omitted++
			return nil
		}
		if len(files) == maxFiles {
			return errors.New("authoring workspace contains too many files")
		}
		contents, readErr := readFile(root, name)
		if readErr != nil {
			return readErr
		}
		files = append(files, File{Path: name, Digest: digest(contents), Size: int64(len(contents))})
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list authoring workspace: %w", err)
	}
	return files, omitted, nil
}

// Read returns one authored text file and its content precondition.
func (workspace Workspace) Read(name string) (File, string, error) {
	if err := validatePath(name); err != nil {
		return File{}, "", err
	}
	root, err := os.OpenRoot(workspace.root)
	if err != nil {
		return File{}, "", fmt.Errorf("open authoring workspace: %w", err)
	}
	defer func() { _ = root.Close() }()
	if err := requireSafeParents(root, name); err != nil {
		return File{}, "", err
	}
	contents, err := readFile(root, name)
	if err != nil {
		return File{}, "", err
	}
	if err := validateContent(name, contents); err != nil {
		return File{}, "", err
	}
	return File{Path: name, Digest: digest(contents), Size: int64(len(contents))}, string(contents), nil
}

// Export copies the authored files below prefix into a private directory. It
// never copies links, special files, or protected content.
func (workspace Workspace) Export(prefix, destination string) error {
	files, _, err := workspace.List()
	if err != nil {
		return err
	}
	found := false
	for _, file := range files {
		if !strings.HasPrefix(file.Path, prefix+"/") {
			continue
		}
		found = true
		observed, contents, err := workspace.Read(file.Path)
		if err != nil {
			return err
		}
		if observed.Digest != file.Digest {
			return refuse(file.Path, "file changed while copying")
		}
		target := filepath.Join(destination, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, []byte(contents), 0o600); err != nil {
			return err
		}
	}
	if !found {
		return refuse(prefix, "no authored files found")
	}
	return nil
}

// ValidName reports whether a template or deployment name fits the layout.
func ValidName(name string) bool { return objectPattern.MatchString(name) }

// Preview validates a complete change set against current contents.
func (workspace Workspace) Preview(changes []Change) (Plan, error) {
	root, err := os.OpenRoot(workspace.root)
	if err != nil {
		return Plan{}, fmt.Errorf("open authoring workspace: %w", err)
	}
	defer func() { _ = root.Close() }()
	return preview(root, changes)
}

// Commit writes one exact previewed change set. The before hook runs after the
// plan is recomputed under the workspace lock and before the first write. On a
// partial failure the returned paths name every file that was replaced.
func (workspace Workspace) Commit(planID string, changes []Change, before func(Plan) error) (Plan, []string, error) {
	root, err := os.OpenRoot(workspace.root)
	if err != nil {
		return Plan{}, nil, fmt.Errorf("open authoring workspace: %w", err)
	}
	defer func() { _ = root.Close() }()
	unlock, err := lock(root)
	if err != nil {
		return Plan{}, nil, fmt.Errorf("lock authoring workspace: %w", err)
	}
	defer unlock()
	plan, err := preview(root, changes)
	if err != nil {
		return Plan{}, nil, err
	}
	if plan.PlanID != planID {
		return Plan{}, nil, errors.New("authoring changes do not match the reviewed plan")
	}
	if err := before(plan); err != nil {
		return Plan{}, nil, err
	}
	written := make([]string, 0, len(changes))
	for _, change := range changes {
		if err := replaceFile(root, change); err != nil {
			return plan, written, fmt.Errorf("write %q: %w", change.Path, err)
		}
		written = append(written, change.Path)
	}
	return plan, written, nil
}

func preview(root *os.Root, changes []Change) (Plan, error) {
	if len(changes) == 0 || len(changes) > maxChanges {
		return Plan{}, fmt.Errorf("between 1 and %d changes are required", maxChanges)
	}
	planned, seen, total := make([]PlannedChange, 0, len(changes)), map[string]struct{}{}, 0
	for _, change := range changes {
		if err := validatePath(change.Path); err != nil {
			return Plan{}, err
		}
		folded := strings.ToLower(change.Path)
		if _, duplicate := seen[folded]; duplicate {
			return Plan{}, refuse(change.Path, "path is changed more than once")
		}
		seen[folded] = struct{}{}
		if total += len(change.Content); total > maxChangeBytes {
			return Plan{}, errors.New("authoring change set is too large")
		}
		if err := validateContent(change.Path, []byte(change.Content)); err != nil {
			return Plan{}, err
		}
		if change.ExpectedDigest != Absent && !digestPattern.MatchString(change.ExpectedDigest) {
			return Plan{}, refuse(change.Path, "expectedDigest must be the observed digest or \"absent\"")
		}
		if err := requireSafeParents(root, change.Path); err != nil {
			return Plan{}, err
		}
		if err := requirePrecondition(root, change); err != nil {
			return Plan{}, err
		}
		action := "revise"
		if change.ExpectedDigest == Absent {
			action = "create"
		}
		planned = append(planned, PlannedChange{Path: change.Path, Action: action,
			ExpectedDigest: change.ExpectedDigest, ContentDigest: digest([]byte(change.Content)),
			Size: len(change.Content)})
	}
	slices.SortFunc(planned, func(left, right PlannedChange) int { return strings.Compare(left.Path, right.Path) })
	binding, err := json.Marshal(planned)
	if err != nil {
		return Plan{}, err
	}
	encoded := digest(binding)
	return Plan{PlanID: "authoring-" + strings.TrimPrefix(encoded, "sha256:")[:32],
		PlanDigest: encoded, Changes: planned}, nil
}

func requirePrecondition(root *os.Root, change Change) error {
	contents, err := readFile(root, change.Path)
	if errors.Is(err, fs.ErrNotExist) {
		if change.ExpectedDigest == Absent {
			return nil
		}
		return refuse(change.Path, "file no longer exists")
	}
	if err != nil {
		return err
	}
	if change.ExpectedDigest == Absent {
		return refuse(change.Path, "file already exists")
	}
	if digest(contents) != change.ExpectedDigest {
		return refuse(change.Path, "content changed since it was observed")
	}
	return nil
}

func replaceFile(root *os.Root, change Change) error {
	if err := requireSafeParents(root, change.Path); err != nil {
		return err
	}
	parent := path.Dir(change.Path)
	if err := root.MkdirAll(parent, 0o700); err != nil {
		return err
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	temporary := path.Join(parent, ".ainfra-authoring-"+hex.EncodeToString(suffix))
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := io.WriteString(file, change.Content)
	err = errors.Join(writeErr, file.Sync(), file.Close())
	if err == nil {
		err = requirePrecondition(root, change)
	}
	if err == nil {
		err = root.Rename(temporary, change.Path)
	}
	if err != nil {
		return errors.Join(err, root.Remove(temporary))
	}
	return nil
}

func lock(root *os.Root) (func(), error) {
	directory, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(directory.Fd()), syscall.LOCK_EX); err != nil {
		return nil, errors.Join(err, directory.Close())
	}
	return func() {
		_ = syscall.Flock(int(directory.Fd()), syscall.LOCK_UN)
		_ = directory.Close()
	}, nil
}

func readFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, refuse(name, "regular file required")
	}
	// O_NONBLOCK keeps a file swapped for a pipe from blocking the server.
	file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	opened, statErr := file.Stat()
	if statErr != nil || !os.SameFile(info, opened) {
		return nil, errors.Join(refuse(name, "file changed while opening"), file.Close())
	}
	contents, readErr := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err := errors.Join(readErr, file.Close()); err != nil {
		return nil, err
	}
	if len(contents) > maxFileBytes {
		return nil, refuse(name, "file exceeds size limit")
	}
	return contents, nil
}

func requireSafeParents(root *os.Root, name string) error {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		info, err := root.Lstat(parent)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return refuse(name, "every parent must be a non-symlink directory")
		}
	}
	return nil
}

func validatePath(name string) error {
	segments := strings.Split(name, "/")
	if path.IsAbs(name) || path.Clean(name) != name || len(segments) < 3 || len(segments) > maxDepth {
		return refuse(name, "use templates/NAME/... or deployments/NAME/FILE")
	}
	for index, segment := range segments {
		last := index == len(segments)-1
		if !segmentPattern.MatchString(segment) && (!last || !slices.Contains(hiddenFiles, segment)) {
			return refuse(name, "path contains an unsupported or hidden name")
		}
		if protected(segment) {
			return refuse(name, "state, plan, lock, cache, and credential files are protected")
		}
	}
	if !objectPattern.MatchString(segments[1]) {
		return refuse(name, "template or deployment name is invalid")
	}
	switch segments[0] {
	case "templates":
		if len(segments) == 3 && (slices.Contains(templateFiles, segments[2]) || segments[2] == ".gitignore") ||
			len(segments) > 3 && slices.Contains(templateDirectories, segments[2]) {
			return nil
		}
	case "deployments":
		if len(segments) == 3 && (segments[2] == "known_hosts" || segments[2] == ".gitignore" ||
			slices.ContainsFunc(deploymentSuffixes, func(suffix string) bool {
				return strings.HasSuffix(segments[2], suffix)
			})) {
			return nil
		}
	}
	return refuse(name, "path is outside the template and deployment layout")
}

func visibleDirectory(name string) bool {
	segments := strings.Split(name, "/")
	if len(segments) > maxDepth-1 || segments[0] != "templates" && segments[0] != "deployments" {
		return false
	}
	for _, segment := range segments {
		if !segmentPattern.MatchString(segment) || protected(segment) {
			return false
		}
	}
	return true
}

func protected(segment string) bool {
	name := strings.ToLower(segment)
	return slices.Contains(protectedNames, name) || strings.HasSuffix(name, ".tfstate") ||
		strings.Contains(name, ".tfstate.") ||
		slices.ContainsFunc(protectedSuffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
}

func validateContent(name string, contents []byte) error {
	if len(contents) > maxFileBytes {
		return refuse(name, "file exceeds size limit")
	}
	if !utf8.Valid(contents) || bytes.IndexByte(contents, 0) >= 0 {
		return refuse(name, "UTF-8 text required")
	}
	if credentialShapes.Match(contents) {
		return refuse(name, "content contains a private key or access token")
	}
	return nil
}

func digest(contents []byte) string {
	sum := sha256.Sum256(contents)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func refuse(name, reason string) error {
	return &security.Refusal{Policy: "authoring", Path: name, Reason: reason}
}
