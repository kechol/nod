package hookio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain moves the test temporary directories out of /tmp when the system
// puts them there (Linux): nod treats /tmp as scratch, so a project or home
// directory under it would not test the outside of a project.
func TestMain(m *testing.M) {
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	root, rerr := filepath.EvalSymlinks("/tmp")
	if err != nil || rerr != nil || tmp != root && !strings.HasPrefix(tmp, root+"/") {
		os.Exit(m.Run())
	}
	cache, err := os.UserCacheDir()
	if err == nil {
		err = os.MkdirAll(cache, 0o700)
	}
	dir := ""
	if err == nil {
		dir, err = os.MkdirTemp(cache, "nod-test-")
	}
	if err != nil {
		os.Exit(m.Run())
	}
	os.Setenv("TMPDIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
