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
		Title:   "Autogenous welding in airplane construction",
		Year:    1929,
		Authors: []paper.Author{{Family: "Kuchel", Given: "Ludwig"}},
		Tags:    []string{"aerodynamics"},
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

	err := reviseCapture(connector.Revision{Dir: dir, Tags: []string{"aerodynamics", "welding"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := paper.LoadInfo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.Tags, ",") != "aerodynamics,welding" {
		t.Errorf("tags on disk = %v", p.Tags)
	}
}

func TestProjectChosenAfterFilingIsAttachedAndUndone(t *testing.T) {
	project := sandbox(t)
	dir, _ := capture(t, "", "")
	copyDir := filepath.Join(shelfOf(project), filepath.Base(dir))

	if err := reviseCapture(connector.Revision{Dir: dir, Tags: []string{"aerodynamics"},
		Target: project, Note: "why I saved it"}); err != nil {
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
	if err := reviseCapture(connector.Revision{Dir: dir, Tags: []string{"aerodynamics"},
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
