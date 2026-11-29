package hookio

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFindProject(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	writeFile(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/main\n")
	deep := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}

	detached := filepath.Join(base, "detached")
	writeFile(t, filepath.Join(detached, ".git", "HEAD"), "0123456789abcdef0123456789abcdef01234567\n")

	wt := filepath.Join(base, "wt")
	writeFile(t, filepath.Join(base, "gitdirs", "wt", "HEAD"), "ref: refs/heads/release/1.2\n")
	writeFile(t, filepath.Join(wt, ".git"), "gitdir: ../gitdirs/wt\n")

	outside := filepath.Join(base, "plain")
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		cwd  string
		want Project
	}{
		{repo, Project{Root: repo, Branch: "main"}},
		{deep, Project{Root: repo, Branch: "main"}},
		{detached, Project{Root: detached}},
		{wt, Project{Root: wt, Branch: "release/1.2"}},
		{"", Project{}},
		{"relative/dir", Project{}},
	}
	for _, c := range cases {
		if got := FindProject(c.cwd); got != c.want {
			t.Errorf("FindProject(%q) = %+v, want %+v", c.cwd, got, c.want)
		}
	}
	if got := FindProject(outside); got.Root != "" && got.Root == outside {
		t.Errorf("FindProject(%q) = %+v, want no repository at %s", outside, got, outside)
	}
}
