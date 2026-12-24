package credential

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/projectious-work/ainfra/internal/security"
)

const (
	deliveryPrefix = "delivery-"
	lockName       = ".lock"
)

// deliveryBases returns the directories that can hold delivered files. The
// first one receives new files.
func deliveryBases(runtimeDirectory, runsRoot string) []string {
	var bases []string
	if filepath.IsAbs(runtimeDirectory) {
		info, err := os.Lstat(runtimeDirectory)
		if err == nil && info.IsDir() && info.Mode().Perm() == 0o700 && ownedByUser(info) {
			bases = append(bases, filepath.Join(runtimeDirectory, "ainfra-credentials"))
		}
	}
	if filepath.IsAbs(runsRoot) {
		bases = append(bases, filepath.Join(runsRoot, ".credentials"))
	}
	return bases
}

func ownedByUser(info os.FileInfo) bool {
	status, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(status.Uid) == os.Geteuid()
}

// delivery is one private directory. Its lock proves that the owner is alive.
type delivery struct {
	path string
	lock *os.File
}

func newDelivery(bases []string, deploymentRoot string) (*delivery, error) {
	if len(bases) == 0 {
		return nil, errors.New("no private directory is available for delivery")
	}
	base := bases[0]
	if err := security.EnsurePrivateDir(base); err != nil {
		return nil, errors.New("the private directory for delivery is not usable")
	}
	canonical, err := filepath.EvalSymlinks(base)
	if err != nil || within(deploymentRoot, canonical) {
		return nil, errors.New("the private directory for delivery is inside the deployment")
	}
	unlock, err := lockBase(base)
	if err != nil {
		return nil, errors.New("the private directory for delivery cannot be locked")
	}
	defer unlock()
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return nil, errors.New("no random directory name is available")
	}
	path := filepath.Join(base, deliveryPrefix+hex.EncodeToString(random))
	if err := os.Mkdir(path, 0o700); err != nil {
		return nil, errors.New("the private directory for delivery cannot be created")
	}
	lock, err := os.OpenFile(filepath.Join(path, lockName), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- fixed name in a new private directory
	if err == nil {
		err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) // #nosec G115 -- descriptors are small
	}
	if err != nil {
		if lock != nil {
			_ = lock.Close()
		}
		_ = os.RemoveAll(path)
		return nil, errors.New("the private directory for delivery cannot be locked")
	}
	return &delivery{path: path, lock: lock}, nil
}

// write stores one value and returns the path for the destination variable.
func (target *delivery) write(slot, value string) (string, error) {
	file, err := security.CreatePrivateFile(target.path, slot)
	if err != nil {
		return "", errors.New("the private file cannot be created")
	}
	_, writeErr := file.WriteString(value)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", errors.New("the private file cannot be written")
	}
	return filepath.Join(target.path, slot), nil
}

func (target *delivery) remove() error {
	if target == nil {
		return nil
	}
	err := os.RemoveAll(target.path)
	_ = target.lock.Close()
	if err != nil {
		return fail(CodeCleanup, "a delivered credential file could not be removed")
	}
	return nil
}

func lockBase(base string) (func(), error) {
	file, err := os.OpenFile(filepath.Join(base, lockName), os.O_RDWR|os.O_CREATE, 0o600) // #nosec G304 -- fixed name in a private directory
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil { // #nosec G115 -- descriptors are small
		_ = file.Close()
		return nil, err
	}
	return func() { _ = file.Close() }, nil
}

// StaleDeliveries lists delivery directories whose owner no longer runs. It
// changes nothing.
func StaleDeliveries(runtimeDirectory, runsRoot string) []string {
	var stale []string
	for _, base := range deliveryBases(runtimeDirectory, runsRoot) {
		stale = append(stale, staleIn(base)...)
	}
	slices.Sort(stale)
	return stale
}

func staleIn(base string) []string {
	if _, err := os.Lstat(filepath.Join(base, lockName)); err != nil {
		return nil
	}
	unlock, err := lockBase(base)
	if err != nil {
		return nil
	}
	defer unlock()
	return abandoned(base)
}

// abandoned requires the base lock, because a directory exists for a moment
// before its owner holds the lock.
func abandoned(base string) []string {
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	var stale []string
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), deliveryPrefix) {
			continue
		}
		path := filepath.Join(base, entry.Name())
		lock, err := os.OpenFile(filepath.Join(path, lockName), os.O_RDWR, 0) // #nosec G304 -- fixed name in a private directory
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				stale = append(stale, path)
			}
			continue
		}
		if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil { // #nosec G115 -- descriptors are small
			stale = append(stale, path)
		}
		_ = lock.Close()
	}
	return stale
}

// RemoveStaleDeliveries removes the directories StaleDeliveries reports.
func RemoveStaleDeliveries(runtimeDirectory, runsRoot string) error {
	for _, base := range deliveryBases(runtimeDirectory, runsRoot) {
		if _, err := os.Lstat(filepath.Join(base, lockName)); err != nil {
			continue
		}
		if err := removeStaleIn(base); err != nil {
			return err
		}
	}
	return nil
}

func removeStaleIn(base string) error {
	unlock, err := lockBase(base)
	if err != nil {
		return fail(CodeCleanup, "%s", errStaleRemoval)
	}
	defer unlock()
	for _, path := range abandoned(base) {
		if err := os.RemoveAll(path); err != nil {
			return fail(CodeCleanup, "%s", errStaleRemoval)
		}
	}
	return nil
}
