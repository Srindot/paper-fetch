package bib

import (
	"regexp"
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/paper"
)

// unescapedRe finds a LaTeX special character that is not preceded by a
// backslash, which is what would break compilation.
var unescapedRe = regexp.MustCompile(`[^\\]([&%#])`)

func sample() *paper.Paper {
	return &paper.Paper{
		Title:   "Design & Control of a 100% Soft Robot_Arm",
		Authors: []paper.Author{paper.ParseName("Jan van der Berg"), paper.ParseName("Müller, Anna")},
		Year:    2024,
		Type:    paper.TypeArticle,
		Journal: "Mechanism and Machine Theory",
		Volume:  "191",
		Pages:   "105--119",
		DOI:     "10.1016/j.mechmachtheory.2023.105500",
	}
}

// A title containing & or % produced a .bib file that would not compile.
func TestGenerateEscapesLaTeX(t *testing.T) {
	out := Generate(sample())
	for _, seq := range []string{`\&`, `\%`, `\_`} {
		if !strings.Contains(out, seq) {
			t.Errorf("missing escape %q in:\n%s", seq, out)
		}
	}
	if unescapedRe.MatchString(out) {
		t.Errorf("unescaped special character:\n%s", out)
	}
}

// Without the extra braces a BibTeX style lowercases acronyms, turning BERT
// into "bert" in the printed bibliography.
func TestGenerateProtectsTitleCase(t *testing.T) {
	p := sample()
	p.Title = "BERT for GAN Evaluation"
	if !strings.Contains(Generate(p), "{{BERT for GAN Evaluation}}") {
		t.Errorf("title not brace-protected:\n%s", Generate(p))
	}
}

// The old shell version emitted @article for everything and carried only
// title, author, year and url.
func TestGenerateCarriesFullRecord(t *testing.T) {
	out := Generate(sample())
	for _, want := range []string{"@article{", "journal", "volume", "pages", "doi"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestGenerateEntryTypeFollowsItemType(t *testing.T) {
	p := sample()
	p.Type = paper.TypeConference
	if !strings.HasPrefix(Generate(p), "@inproceedings{") {
		t.Errorf("wrong entry type:\n%s", Generate(p))
	}
}

func TestAuthorOrderIsUnambiguous(t *testing.T) {
	out := Generate(sample())
	if !strings.Contains(out, "van der Berg, Jan and Müller, Anna") {
		t.Errorf("author field wrong:\n%s", out)
	}
}

func TestRekeyReplacesUpstreamKey(t *testing.T) {
	up := "@article{Kober_2013, title={A survey}, year={2013}}"
	got := rekey(up, "kober2013reinforcement")
	if !strings.HasPrefix(got, "@article{kober2013reinforcement,") {
		t.Errorf("rekey failed: %s", got)
	}
	if !strings.Contains(got, "title={A survey}") {
		t.Errorf("rekey damaged the entry: %s", got)
	}
}
