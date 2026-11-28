package contents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/paper"
)

// write lays down a paper directory the way the CLI does.
func write(t *testing.T, root, name string, p *paper.Paper, bib string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := paper.SaveInfo(dir, p); err != nil {
		t.Fatal(err)
	}
	if bib != "" {
		if err := os.WriteFile(filepath.Join(dir, paper.BibFile), []byte(bib), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func kober() *paper.Paper {
	return &paper.Paper{
		ID:    "doi:10.1177/0278364913495721",
		Title: "Reinforcement learning in robotics: A survey",
		Authors: []paper.Author{
			{Given: "Jens", Family: "Kober"},
			{Given: "J. Andrew", Family: "Bagnell"},
			{Given: "Jan", Family: "Peters"},
		},
		Year:     2013,
		Abstract: "Reinforcement learning offers to robotics\na framework and set of tools\nfor the design of difficult behaviors.",
		DOI:      "10.1177/0278364913495721",
		Journal:  "The International Journal of Robotics Research",
		Tags:     []string{"control", "robotics"},
	}
}

func ho() *paper.Paper {
	return &paper.Paper{
		ID:       "arxiv:2006.11239",
		Title:    "Denoising Diffusion Probabilistic Models",
		Authors:  []paper.Author{{Given: "Jonathan", Family: "Ho"}},
		Year:     2020,
		Abstract: "We present high quality image synthesis results.",
		ArxivID:  "2006.11239",
		Tags:     []string{"vision"},
	}
}

func read(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestUpdateCreatesGroupedByTag(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Kober_2013_rl", kober(), "@article{kober2013reinforcement,\n  title = {{Reinforcement learning}},\n}")
	write(t, dir, "Ho_2020_ddpm", ho(), "@misc{ho2020denoising}")

	n, err := Update(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Kober carries two tags: one full entry and one cross-reference.
	if n != 3 {
		t.Fatalf("added %d entries, want 3", n)
	}

	got := read(t, dir)
	for _, want := range []string{
		"## control", "## robotics", "## vision",
		"### Reinforcement learning in robotics: A survey",
		"### Denoising Diffusion Probabilistic Models",
		"**Jens Kober, J. Andrew Bagnell, Jan Peters**",
		"```bibtex",
		"@article{kober2013reinforcement,",
		"[doi:10.1177/0278364913495721]",
		"[arXiv:2006.11239]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("contents.md is missing %q\n---\n%s", want, got)
		}
	}

	// The full entry lands under the first tag; the other tag links to it.
	if strings.Count(got, "### Reinforcement learning in robotics: A survey") != 1 {
		t.Error("the abstract was duplicated across tag sections")
	}
	if !strings.Contains(got, "- [Reinforcement learning in robotics: A survey](#reinforcement-learning-in-robotics-a-survey)") {
		t.Errorf("no cross-reference under the second tag\n---\n%s", got)
	}
}

func TestUpdateIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Kober_2013_rl", kober(), "@article{kober2013reinforcement}")

	if _, err := Update(dir); err != nil {
		t.Fatal(err)
	}
	first := read(t, dir)

	n, err := Update(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("second run added %d entries, want 0", n)
	}
	if read(t, dir) != first {
		t.Error("a second run rewrote the file")
	}
}

// The central promise: what you write in this file is never touched.
func TestUpdatePreservesHandEdits(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Kober_2013_rl", kober(), "@article{kober2013reinforcement}")
	if _, err := Update(dir); err != nil {
		t.Fatal(err)
	}

	edited := read(t, dir) + "\n> My own closing note, kept by hand.\n"
	edited = strings.Replace(edited, "## robotics", "## robotics\n\nEverything below came out of the arm lab reading group.\n", 1)
	if err := os.WriteFile(filepath.Join(dir, File), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	// A new paper arrives in a tag that already exists, and in a new one.
	p := ho()
	p.Tags = []string{"robotics", "vision"}
	write(t, dir, "Ho_2020_ddpm", p, "@misc{ho2020denoising}")
	if _, err := Update(dir); err != nil {
		t.Fatal(err)
	}

	got := read(t, dir)
	for _, want := range []string{
		"Everything below came out of the arm lab reading group.",
		"> My own closing note, kept by hand.",
		"### Reinforcement learning in robotics: A survey",
		"### Denoising Diffusion Probabilistic Models",
		"## vision",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("hand-edited file lost %q\n---\n%s", want, got)
		}
	}
}

func TestUpdateMatchesExistingSectionHeadings(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Ho_2020_ddpm", ho(), "")

	// A section the user titled themselves, in their own capitalisation.
	seed := "# Contents\n\n## Vision\n\nPapers on perception.\n"
	if err := os.WriteFile(filepath.Join(dir, File), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(dir); err != nil {
		t.Fatal(err)
	}

	got := read(t, dir)
	if strings.Contains(got, "## vision") {
		t.Errorf("created a duplicate section instead of reusing '## Vision'\n---\n%s", got)
	}
	if !strings.Contains(got, "Papers on perception.") {
		t.Error("the user's section text was dropped")
	}
	if !strings.Contains(got, "### Denoising Diffusion Probabilistic Models") {
		t.Error("the entry was not added under the existing section")
	}
}

func TestUpdateSectionsUntaggedPapers(t *testing.T) {
	dir := t.TempDir()
	p := ho()
	p.Tags = nil
	write(t, dir, "Ho_2020_ddpm", p, "")

	if _, err := Update(dir); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir); !strings.Contains(got, "## untagged") {
		t.Errorf("untagged paper was not filed\n---\n%s", got)
	}
}

func TestUpdateIgnoresNonPaperDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "figures"), 0o755); err != nil {
		t.Fatal(err)
	}
	n, err := Update(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("added %d entries for a directory with no papers", n)
	}
	if _, err := os.Stat(filepath.Join(dir, File)); err == nil {
		t.Error("created contents.md with nothing to list")
	}
}

// A '##' line inside a BibTeX block must not be mistaken for a tag section.
func TestParseIgnoresHeadingsInsideCodeFences(t *testing.T) {
	src := "# Contents\n\n## robotics\n\n```bibtex\n@misc{x,\n  note = {## not a heading}\n}\n```\n"
	d := parse(src)
	if len(d.sections) != 1 {
		t.Fatalf("parsed %d sections, want 1", len(d.sections))
	}
}

func TestAnchorMatchesRenderedHeading(t *testing.T) {
	cases := map[string]string{
		"Reinforcement learning in robotics: A survey": "reinforcement-learning-in-robotics-a-survey",
		"YOLOv8: A Review":            "yolov8-a-review",
		"Müller's method (revisited)": "mullers-method-revisited",
	}
	for title, want := range cases {
		if got := anchor(title); got != want {
			t.Errorf("anchor(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestParagraphsCollapsesWrapping(t *testing.T) {
	in := "One line\nwrapped awkwardly.\n\nA second\nparagraph."
	want := "One line wrapped awkwardly.\n\nA second paragraph."
	if got := paragraphs(in); got != want {
		t.Errorf("paragraphs() = %q, want %q", got, want)
	}
}

// A tag the resolver attached must not outrank a tag the user chose.
func TestPrimaryTagPrefersUserTags(t *testing.T) {
	p := ho()
	p.Tags = []string{"arxiv:cs.lg", "vision"}
	if got := (item{paper: p}).tags(); got[0] != "vision" {
		t.Errorf("primary tag = %q, want \"vision\"", got[0])
	}
}

func TestMetaLineOmitsMissingFiles(t *testing.T) {
	dir := t.TempDir()
	// Filed without a document, as a paywalled DOI is.
	write(t, dir, "Kober_2013_rl", kober(), "@article{kober2013reinforcement}")
	if _, err := Update(dir); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir); strings.Contains(got, "[PDF]") {
		t.Errorf("linked a paper.pdf that does not exist\n---\n%s", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "Kober_2013_rl", paper.PDFFile), []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, File)); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(dir); err != nil {
		t.Fatal(err)
	}
	if got := read(t, dir); !strings.Contains(got, "[PDF](./Kober_2013_rl/paper.pdf)") {
		t.Errorf("did not link an existing paper.pdf\n---\n%s", got)
	}
}
