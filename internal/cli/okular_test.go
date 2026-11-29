package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/srindot/paper-fetch/internal/citations"
)

const sampleDocdata = `<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE documentInfo>
<documentInfo url="%s/paper.pdf">
 <generalInfo>
  <history>
   <oldPage viewport="3;C2:0.49:0.02:1"/>
   <current viewport="7;C2:0.499414:0.793607:1"/>
  </history>
 </generalInfo>
</documentInfo>
`

func TestOkularPositionIsReadForThisPaperOnly(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "library", "Ghasemi_2024")
	proj := filepath.Join(dir, "thesis", "literature_survey", "Ghasemi_2024")
	file := filepath.Join(dir, "rec.xml")

	// Okular opened the project copy: same paper, a different path.
	if err := os.WriteFile(file, []byte(fmt.Sprintf(sampleDocdata, proj)), 0o644); err != nil {
		t.Fatal(err)
	}
	s, ok := readSpot(file, []string{lib, proj})
	if !ok || s.Page != 8 {
		t.Fatalf("spot = %+v %v, want page 8 (index 7 from zero)", s, ok)
	}

	// Another paper that happens to have the same size shares the record's
	// name. Its position must not be shown as this one's.
	if _, ok := readSpot(file, []string{lib}); ok {
		t.Error("a record for a different path was believed")
	}
}

func TestProgressBar(t *testing.T) {
	unicodeOK = true
	if d, l := progressBar(0.5, 10); d != "━━━━━" || l != "─────" {
		t.Errorf("half = %q %q", d, l)
	}
	if d, l := progressBar(1.4, 4); d != "━━━━" || l != "" {
		t.Errorf("over = %q %q", d, l)
	}
}

func TestSearchLineIsTitleThenAuthors(t *testing.T) {
	w := citations.Work{Title: "Q-learning", Authors: []string{"C. Watkins", "P. Dayan", "A. B", "C. D"}}
	if got := searchLine(w); got != "Q-learning — C. Watkins, P. Dayan, A. B, et al." {
		t.Errorf("searchLine = %q", got)
	}
	if got := searchLine(citations.Work{Title: "Alone"}); got != "Alone" {
		t.Errorf("no authors = %q", got)
	}
}
