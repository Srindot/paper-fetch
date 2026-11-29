package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/srindot/paper-fetch/internal/connector"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// sandbox points the library at a temporary directory and returns a project.
func sandbox(t *testing.T) (project string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("FETCHPAPER_LIBRARY", filepath.Join(root, "library"))
	t.Setenv("FETCHPAPER_INDEX", filepath.Join(root, "index.json"))
	project = filepath.Join(root, "thesis", "ch3")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	return project
}

func capture(t *testing.T, target, note string) (string, *paper.Paper) {
	t.Helper()
	pdf := filepath.Join(t.TempDir(), "staged.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4\nbody\n%%EOF\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := &paper.Paper{
		Title:    "Autogenous welding in airplane construction",
		Year:     1929,
		Authors:  []paper.Author{{Family: "Kuchel", Given: "Ludwig"}},
		Keywords: []string{"aerodynamics"},
	}
	dir, err := fileCapture(connector.Capture{Key: "s/a", Paper: p, PDF: pdf, Target: target, Note: note})
	if err != nil {
		t.Fatal(err)
	}
	return dir, p
}

func TestTagsTypedAfterFilingReachInfoYAML(t *testing.T) {
	sandbox(t)
	dir, _ := capture(t, "", "")

	tagsOnDisk := func() string {
		t.Helper()
		p, err := paper.LoadInfo(dir)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(p.Tags, ",")
	}

	// Typed a long tag by mistake, removed it, typed the right ones: only
	// the right ones remain.
	steps := [][]string{{}, {"robotics SLAM Vision"}, {}, {"SLAM"}, {"SLAM", "Vision"}}
	for i := 1; i < len(steps); i++ {
		if err := reviseCapture(connector.Revision{Dir: dir, Tags: steps[i], PrevTags: steps[i-1]}); err != nil {
			t.Fatal(err)
		}
	}
	if got := tagsOnDisk(); got != "SLAM,Vision" {
		t.Errorf("tags on disk = %q, want SLAM,Vision", got)
	}

	// A tag the popup never knew about (added with t meanwhile) survives
	// the popup's next edit.
	if err := paper.SetTags(dir, []string{"SLAM", "Vision", "mine"}); err != nil {
		t.Fatal(err)
	}
	if err := reviseCapture(connector.Revision{Dir: dir, Tags: []string{"SLAM"}, PrevTags: []string{"SLAM", "Vision"}}); err != nil {
		t.Fatal(err)
	}
	if got := tagsOnDisk(); got != "SLAM,mine" {
		t.Errorf("tags on disk = %q, want SLAM,mine", got)
	}
}

func TestProjectChosenAfterFilingIsAttachedAndUndone(t *testing.T) {
	project := sandbox(t)
	dir, _ := capture(t, "", "")
	copyDir := filepath.Join(shelfOf(project), filepath.Base(dir))

	if err := reviseCapture(connector.Revision{Dir: dir, Target: project, Note: "why I saved it"}); err != nil {
		t.Fatal(err)
	}
	if !isFile(filepath.Join(copyDir, paper.PDFFile)) {
		t.Fatal("picking a project after filing should attach the paper there")
	}
	notes, _ := os.ReadFile(filepath.Join(copyDir, paper.NotesFile))
	if !strings.Contains(string(notes), "why I saved it") {
		t.Errorf("notes = %q, want the browser note", notes)
	}

	// Changing your mind in the popup takes it back off the shelf.
	if err := reviseCapture(connector.Revision{Dir: dir,
		Target: "", Previous: project, Note: "why I saved it", PrevNote: "why I saved it"}); err != nil {
		t.Fatal(err)
	}
	if isDir(copyDir) {
		t.Error("the copy this save made should be removed when the project is unpicked")
	}
	if !isFile(filepath.Join(dir, paper.PDFFile)) {
		t.Error("the library copy must survive")
	}
}

func TestNotesYouWroteAreNeverOverwritten(t *testing.T) {
	sandbox(t)
	dir, p := capture(t, "", "first thought")
	notes := filepath.Join(dir, paper.NotesFile)
	if b, _ := os.ReadFile(notes); !strings.Contains(string(b), "first thought") {
		t.Fatalf("a library-only save should keep its note: %q", b)
	}

	mine := "# " + p.Title + "\n\nmy own reading notes\n"
	if err := os.WriteFile(notes, []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	seedNote(dir, p.Title, "first thought", "edited in the popup")
	if b, _ := os.ReadFile(notes); string(b) != mine {
		t.Errorf("notes were overwritten: %q", b)
	}
}

func TestPendingMarkerLivesUntilTheDocumentIsFiled(t *testing.T) {
	sandbox(t)
	key := "sess1/item-a"
	f := filepath.Join(library.PendingDir(), pendingName(key))

	trackPending(connector.Event{Kind: connector.EventOpened, Key: key, Title: "A paper"})
	if !isFile(f) {
		t.Fatal("opening a capture should leave a marker for the browser")
	}
	got := readPending(time.Now())
	if len(got) != 1 || got[0].Title != "A paper" || got[0].Arrived {
		t.Fatalf("pending = %+v", got)
	}

	trackPending(connector.Event{Kind: connector.EventAttached, Key: key})
	if got := readPending(time.Now()); len(got) != 1 || !got[0].Arrived {
		t.Errorf("after the document arrives: %+v", got)
	}

	trackPending(connector.Event{Kind: connector.EventFiled, Key: key})
	if isFile(f) {
		t.Error("filing should remove the marker")
	}

	// A marker nobody cleared is not shown forever.
	trackPending(connector.Event{Kind: connector.EventOpened, Key: key, Title: "stale"})
	if got := readPending(time.Now().Add(10 * time.Minute)); len(got) != 0 {
		t.Errorf("stale marker still shown: %+v", got)
	}
}

func TestKeywordsStayOutOfTags(t *testing.T) {
	sandbox(t)
	dir, _ := capture(t, "", "")
	p, err := paper.LoadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tags) != 0 || strings.Join(p.Keywords, ",") != "aerodynamics" {
		t.Errorf("tags %v keywords %v", p.Tags, p.Keywords)
	}
}

// Saving a paper you already own keeps its tags and adds the new ones.
func TestSavingAgainKeepsYourTags(t *testing.T) {
	sandbox(t)
	dir, _ := capture(t, "", "")
	if err := paper.SetTags(dir, []string{"mine"}); err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(t.TempDir(), "again.pdf")
	os.WriteFile(pdf, []byte("%PDF-1.4\nbody\n%%EOF\n"), 0o644)
	again := &paper.Paper{Title: "Autogenous welding in airplane construction", Year: 1929,
		Authors: []paper.Author{{Family: "Kuchel", Given: "Ludwig"}}, Tags: []string{"new"}}
	if _, err := fileCapture(connector.Capture{Key: "s2/a", Paper: again, PDF: pdf}); err != nil {
		t.Fatal(err)
	}
	p, _ := paper.LoadInfo(dir)
	if strings.Join(p.Tags, ",") != "mine,new" {
		t.Errorf("tags = %v, want mine,new", p.Tags)
	}
}
