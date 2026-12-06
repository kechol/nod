package store

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// CardsLockPath is the lock that serializes every write to cards, proposals
// and state.json under root.
func CardsLockPath(root string) string { return filepath.Join(root, "cards", ".lock") }

// WithLock runs fn while holding an exclusive flock on path, creating the
// lock file (0600) and its directory (0700) if needed. flock locks are held per
// open file, so callers in one process exclude each other as well as other
// processes.
func WithLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, filePerm)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock %s: %w", filepath.Base(path), err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}
