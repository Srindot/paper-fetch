package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// gitInfo is what the projects list says about a project kept in git: where
// it is pushed, and whose it is.
type gitInfo struct {
	Root   string // the repository's top directory
	Remote string // owner/repo, from origin
	Author string // whoever made the most commits
	Mine   bool   // the author is you, by git's user.name
}

// repoRoot finds the git repository holding dir, without running git.
func repoRoot(dir string) string {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if exists(filepath.Join(d, ".git")) {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// lookupGit describes the repository holding dir, or returns nil when there
// is none (or no git to ask).
func lookupGit(dir, me string) *gitInfo {
	root := repoRoot(dir)
	if root == "" {
		return nil
	}
	gi := &gitInfo{Root: root}
	if out, err := gitOut(root, "config", "--get", "remote.origin.url"); err == nil {
		gi.Remote = remoteName(out)
	}
	if out, err := gitOut(root, "log", "--no-merges", "-n", "500", "--format=%an"); err == nil {
		gi.Author = mostFrequent(strings.Split(out, "\n"))
	}
	gi.Mine = gi.Author != "" && strings.EqualFold(gi.Author, me)
	return gi
}

// gitUser is your own name as git knows it.
func gitUser() string {
	out, _ := gitOut("", "config", "--get", "user.name")
	return out
}

func gitOut(dir string, args ...string) (string, error) {
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// remoteName shortens an origin URL to owner/repo:
// git@github.com:alice/thesis.git and https://github.com/alice/thesis both
// become alice/thesis.
func remoteName(url string) string {
	u := strings.TrimSuffix(strings.TrimSpace(url), "/")
	u = strings.TrimSuffix(u, ".git")
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
		if j := strings.Index(u, "/"); j >= 0 {
			u = u[j+1:] // drop the host (and any user@ in it)
		}
	} else if i := strings.Index(u, ":"); i >= 0 {
		u = u[i+1:] // scp-like: git@host:owner/repo
	}
	parts := strings.Split(u, "/")
	if len(parts) >= 2 {
		return parts[len(parts)-2] + "/" + parts[len(parts)-1]
	}
	return u
}

func mostFrequent(names []string) string {
	counts := map[string]int{}
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			counts[n]++
		}
	}
	var keys []string
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

// projectName names a project by its repository: thesis/ch3 rather than a
// bare ch3 that every thesis has.
func (gi *gitInfo) projectName(dir string) string {
	rel, err := filepath.Rel(filepath.Dir(gi.Root), dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filepath.Base(dir)
	}
	return filepath.ToSlash(rel)
}
