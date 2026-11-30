package paper

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const handEdited = `# Bibliographic record. Yours to edit.
id: doi:10.1/x
type: article-journal
title: A paper   # I fixed the capitalisation
authors:
    - given: Ada
      family: Lovelace
my_reading_status: halfway
tags:
    - old
`

func writeInfo(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, InfoFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSetTagsPreservesHandEdits(t *testing.T) {
	dir := writeInfo(t, handEdited)
	if err := SetTags(dir, []string{"vision", "control"}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, InfoFile))
	s := string(got)
	for _, want := range []string{
		"# Bibliographic record. Yours to edit.",
		"# I fixed the capitalisation",
		"my_reading_status: halfway",
		"- vision",
		"- control",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("lost %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "- old") {
		t.Errorf("old tag survived:\n%s", s)
	}
}

func TestSetTagsKeepsHardlinks(t *testing.T) {
	dir := writeInfo(t, handEdited)
	project := t.TempDir()
	link := filepath.Join(project, InfoFile)
	if err := os.Link(filepath.Join(dir, InfoFile), link); err != nil {
		t.Skip("filesystem without hardlinks")
	}
	if err := SetTags(dir, []string{"shared"}); err != nil {
		t.Fatal(err)
	}
	a, _ := os.Stat(filepath.Join(dir, InfoFile))
	b, _ := os.Stat(link)
	if !os.SameFile(a, b) {
		t.Fatal("the edit split the hardlink: the project now holds a stale copy")
	}
	got, _ := os.ReadFile(link)
	if !strings.Contains(string(got), "- shared") {
		t.Errorf("project copy did not see the change:\n%s", got)
	}
}

func TestSetTagsAddsTheKeyWhenMissing(t *testing.T) {
	dir := writeInfo(t, "id: x\ntitle: T\n")
	if err := SetTags(dir, []string{"new"}); err != nil {
		t.Fatal(err)
	}
	p, err := LoadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tags) != 1 || p.Tags[0] != "new" {
		t.Errorf("tags = %v", p.Tags)
	}
}

func TestSetTagsRemovesTheKeyWhenEmpty(t *testing.T) {
	dir := writeInfo(t, handEdited)
	if err := SetTags(dir, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, InfoFile))
	if strings.Contains(string(got), "tags:") {
		t.Errorf("empty tags left a key behind:\n%s", got)
	}
}

func TestSetFieldAddsChangesAndRemoves(t *testing.T) {
	dir := writeInfo(t, handEdited)
	if err := SetField(dir, "status", "reading"); err != nil {
		t.Fatal(err)
	}
	if err := SetField(dir, "rating", "4"); err != nil {
		t.Fatal(err)
	}
	p, err := LoadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "reading" || p.Rating != 4 {
		t.Fatalf("status=%q rating=%d", p.Status, p.Rating)
	}
	if err := SetField(dir, "status", ""); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, InfoFile))
	if strings.Contains(string(got), "\nstatus:") {
		t.Errorf("empty value left a key behind:\n%s", got)
	}
	if !strings.Contains(string(got), "# I fixed the capitalisation") {
		t.Errorf("hand edit lost:\n%s", got)
	}
}

func TestSetTagsLeavesNoCopyBehind(t *testing.T) {
	dir := writeInfo(t, handEdited)
	if err := SetTags(dir, []string{"x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, infoBackup)); !os.IsNotExist(err) {
		t.Errorf("the copy kept during the rewrite is still there: %v", err)
	}
}

func TestARewriteCutShortIsRecovered(t *testing.T) {
	// What a crash between truncating and writing leaves: an empty record
	// and the copy kept beside it.
	dir := writeInfo(t, "")
	os.WriteFile(filepath.Join(dir, infoBackup), []byte(handEdited), 0o644)

	p, err := LoadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "A paper" || len(p.Tags) != 1 || p.Tags[0] != "old" {
		t.Errorf("recovered = %+v", p)
	}
	got, _ := os.ReadFile(filepath.Join(dir, InfoFile))
	if !strings.Contains(string(got), "# I fixed the capitalisation") {
		t.Errorf("info.yaml was not restored in place:\n%s", got)
	}
}
