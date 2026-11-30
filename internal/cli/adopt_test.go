package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/paper"
)

// cloneOf copies a tree the way git checks one out: plain files, every
// hardlink broken.
func cloneOf(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(to, strings.TrimPrefix(p, from))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		return copyFile(p, dst)
	})
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(to, ".git"), 0o755)
}

func tagsIn(t *testing.T, dir string) string {
	t.Helper()
	p, err := paper.LoadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(p.Tags, ",")
}

// theirProject is a colleague's thesis with one tagged paper on chapter 3's
// shelf, cloned to a new place; the library is then switched to an empty one
// of your own.
func theirProject(t *testing.T) (clone, copyDir string) {
	t.Helper()
	project := sandbox(t)
	_, p := capture(t, project, "why I read it")
	theirs := filepath.Join(shelfOf(project), p.DirName())
	if err := paper.SetTags(theirs, []string{"their-tag"}); err != nil {
		t.Fatal(err)
	}

	clone = filepath.Join(t.TempDir(), "clones", "thesis")
	cloneOf(t, filepath.Dir(project), clone)
	t.Setenv("FETCHPAPER_LIBRARY", filepath.Join(t.TempDir(), "mine"))
	refreshIndex()
	return clone, filepath.Join(clone, "ch3", litDir, p.DirName())
}

func TestACloneBringsItsPapersIntoYourLibrary(t *testing.T) {
	clone, copyDir := theirProject(t)
	before, _ := os.ReadFile(filepath.Join(copyDir, paper.InfoFile))

	rep, err := adoptHere(clone) // at the top of the repository
	if err != nil || rep.Added != 1 || rep.Joined != 0 {
		t.Fatalf("report = %+v, %v", rep, err)
	}
	libDir := filepath.Join(os.Getenv("FETCHPAPER_LIBRARY"), filepath.Base(copyDir))
	if got := tagsIn(t, libDir); got != "their-tag" {
		t.Errorf("library tags = %q, want the project's", got)
	}
	if !recordedUse(libDir, copyDir) {
		t.Error("the clone is not recorded as a project of the paper")
	}
	after, _ := os.ReadFile(filepath.Join(copyDir, paper.InfoFile))
	if string(before) != string(after) {
		t.Error("adopting changed a file in the clone")
	}

	// Again: nothing new to say.
	if rep, _ := adoptHere(filepath.Join(clone, "ch3")); rep.any() {
		t.Errorf("a second run reported %+v", rep)
	}

	// Deleting the clone leaves the library's copy whole.
	os.RemoveAll(clone)
	if !isFile(filepath.Join(libDir, paper.PDFFile)) || tagsIn(t, libDir) != "their-tag" {
		t.Error("the library lost the paper with the clone")
	}
}

func TestAPaperYouHaveKeepsYourTags(t *testing.T) {
	clone, copyDir := theirProject(t)
	// You already have it, tagged your way.
	dir, _ := capture(t, "", "")
	paper.SetTags(dir, []string{"my-tag"})
	refreshIndex()
	theirInfo, _ := os.ReadFile(filepath.Join(copyDir, paper.InfoFile))

	rep, _ := adoptHere(clone)
	if rep.Added != 0 || rep.Joined != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if got := tagsIn(t, dir); got != "my-tag" {
		t.Errorf("your tags became %q", got)
	}
	if now, _ := os.ReadFile(filepath.Join(copyDir, paper.InfoFile)); string(now) != string(theirInfo) {
		t.Error("their record was rewritten")
	}
	// The identical PDF is now one file, not two.
	a, _ := os.Stat(filepath.Join(dir, paper.PDFFile))
	b, _ := os.Stat(filepath.Join(copyDir, paper.PDFFile))
	if !os.SameFile(a, b) {
		t.Error("the identical PDF was not relinked to the library's")
	}
}

func TestOnlyRepositoriesAreSearchedForShelves(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "a", "b", litDir), 0o755)
	if got := findShelves(dir); len(got) != 0 {
		t.Errorf("a plain directory was searched: %v", got)
	}
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	if got := findShelves(dir); len(got) != 1 {
		t.Errorf("shelves in a repository = %v", got)
	}
}

func TestRemoteName(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:alice/thesis.git":        "alice/thesis",
		"https://github.com/alice/thesis":        "alice/thesis",
		"https://user@gitlab.com/g/sub/repo.git": "sub/repo",
		"ssh://git@host:22/alice/thesis.git":     "alice/thesis",
	} {
		if got := remoteName(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
