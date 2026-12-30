//go:build darwin || linux

package reconcile

import (
	"errors"
	"os"
	"syscall"
)

// FileLocker uses an exclusive advisory lock on the deployment manifest.
type FileLocker struct{}

// ErrBusy states that another operation holds the lock.
var ErrBusy = errors.New("another operation of this deployment is running")

// Lock acquires the operation lock and returns its idempotent release closure.
func (FileLocker) Lock(deploymentRoot, manifestName string) (func() error, error) {
	return lock(deploymentRoot, manifestName, syscall.LOCK_EX)
}

// TryShared acquires the lock together with other readers. It never waits and
// returns ErrBusy while an operation holds the lock.
func (FileLocker) TryShared(deploymentRoot, manifestName string) (func() error, error) {
	release, err := lock(deploymentRoot, manifestName, syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return nil, ErrBusy
	}
	return release, err
}

func lock(deploymentRoot, manifestName string, mode int) (func() error, error) {
	root, err := os.OpenRoot(deploymentRoot)
	if err != nil {
		return nil, err
	}
	file, err := root.Open(manifestName)
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), mode); err != nil {
		_ = file.Close()
		_ = root.Close()
		return nil, err
	}
	released := false
	return func() error {
		if released {
			return nil
		}
		released = true
		unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		closeErr := file.Close()
		rootCloseErr := root.Close()
		if unlockErr != nil {
			return unlockErr
		}
		if closeErr != nil {
			return closeErr
		}
		return rootCloseErr
	}, nil
}
