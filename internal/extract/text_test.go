package extract

import "strings"

import "testing"

// The shell version terminated every PDF line with a markdown hard break,
// freezing the page's wrapping into the text. A phrase that happened to span a
// line break then became unsearchable.
func TestReflowMakesPhrasesSearchable(t *testing.T) {
	in := "We propose a contrastive\nloss over augmented pairs\nof examples.\n"
	got := Reflow(in)
	if !strings.Contains(got, "contrastive loss over augmented pairs") {
		t.Errorf("phrase not rejoined:\n%q", got)
	}
}

func TestReflowKeepsParagraphs(t *testing.T) {
	in := "First paragraph line one\nline two.\n\nSecond paragraph here.\n"
	got := Reflow(in)
	if n := strings.Count(got, "\n\n"); n != 1 {
		t.Errorf("want 1 paragraph break, got %d:\n%q", n, got)
	}
}

// PDFs hyphenate at line ends; leaving the hyphen in makes the whole word
// impossible to find.
func TestReflowDehyphenates(t *testing.T) {
	in := "we use a represen-\ntation learned from data\n"
	got := Reflow(in)
	if !strings.Contains(got, "representation learned") {
		t.Errorf("hyphenation not repaired: %q", got)
	}
	if strings.Contains(got, "represen-") {
		t.Errorf("hyphen left behind: %q", got)
	}
}

// A hyphen before a capitalised word is usually a real compound or a dash,
// not line-end hyphenation.
func TestReflowKeepsRealHyphens(t *testing.T) {
	in := "the state-\nOf-the-art model\n"
	got := Reflow(in)
	if !strings.Contains(got, "state-") {
		t.Errorf("real hyphen removed: %q", got)
	}
}

func TestReflowKeepsHeadingsSeparate(t *testing.T) {
	in := "1. Introduction\nThe field has grown\nrapidly.\n"
	got := Reflow(in)
	if !strings.HasPrefix(got, "1. Introduction\n\n") {
		t.Errorf("heading merged into body:\n%q", got)
	}
}

func TestStripRunningHeads(t *testing.T) {
	page := func(n, body string) string {
		return "Journal of Robotics, Vol 12\n" + body + "\nstill more of it.\n" + n + "\n"
	}
	in := strings.Join([]string{
		page("1", "The manipulator reaches its target."),
		page("2", "Joint torques stay within limits."),
		page("3", "We evaluate on six trajectories."),
		page("4", "Results are reported in Table 2."),
	}, "\f")

	got := StripRunningHeads(in)
	if strings.Contains(got, "Journal of Robotics") {
		t.Errorf("running head not removed:\n%q", got)
	}
	if !strings.Contains(got, "The manipulator reaches its target.") {
		t.Errorf("body text was removed:\n%q", got)
	}
}

func TestCleanIsIdempotentOnPlainText(t *testing.T) {
	in := "A single clean paragraph of text.\n"
	once := Clean(in)
	if twice := Clean(once); twice != once {
		t.Errorf("Clean not stable: %q -> %q", once, twice)
	}
}
