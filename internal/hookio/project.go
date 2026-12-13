package hookio

import (
	"os"
	"path/filepath"
	"strings"
)

// Project describes the git repository that contains a working directory.
type Project struct {
	Root   string // the directory holding .git; "" outside a repository
	Branch string // current branch; "" when detached or unknown
}

// FindProject looks for .git from cwd upward by reading files, without running
// git (D-018). A .git file of a worktree is followed through its gitdir line.
func FindProject(cwd string) Project {
	if cwd == "" || !filepath.IsAbs(cwd) {
		return Project{}
	}
	dir := filepath.Clean(cwd)
	for {
		gitPath := filepath.Join(dir, ".git")
		if fi, err := os.Stat(gitPath); err == nil {
			gitDir := gitPath
			if !fi.IsDir() {
				gitDir = readGitdirFile(gitPath, dir)
			}
			return Project{Root: dir, Branch: readBranch(gitDir)}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return Project{}
		}
		dir = parent
	}
}

func readGitdirFile(path, base string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(b))
	gd, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return ""
	}
	gd = strings.TrimSpace(gd)
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(base, gd)
	}
	return gd
}

func readBranch(gitDir string) string {
	if gitDir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	ref, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "ref:")
	if !ok {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(ref), "refs/heads/")
}
