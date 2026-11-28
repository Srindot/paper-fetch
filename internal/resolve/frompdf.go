package resolve

import (
	"regexp"
	"strings"

	"github.com/srindot/paper-fetch/internal/extract"
	"github.com/srindot/paper-fetch/internal/paper"
	"github.com/srindot/paper-fetch/internal/source"
)

// IdentifiersFromPDF recovers a DOI or arXiv identifier printed in a document.
//
// This is the step that lets a bare PDF reach an authority. The PDF is being
// mined for a lookup key, not for metadata: once an identifier is in hand, the
// record comes from Crossref or arXiv rather than from the page.
func IdentifiersFromPDF(path string) (doi, arxivID string) {
	text, err := extract.FirstPage(path)
	if err == nil {
		doi, arxivID = identifiersFromText(text)
	}

	if doi == "" || arxivID == "" {
		// Document properties carry a DOI on publisher-produced PDFs.
		info := extract.Info(path)
		for _, k := range []string{"Subject", "Keywords", "Title", "doi"} {
			if v := info[k]; v != "" {
				if doi == "" {
					doi = source.DOIFrom(v)
				}
			}
		}
	}

	// The last page sometimes carries the DOI when the first does not.
	if doi == "" {
		if tail, err := extract.Raw(path, 1, 0); err == nil {
			doi = source.DOIFrom(tail)
		}
	}
	return doi, arxivID
}

var arxivStampRe = regexp.MustCompile(`(?i)arxiv:\s*(\d{4}\.\d{4,5})`)

func identifiersFromText(text string) (doi, arxivID string) {
	if m := arxivStampRe.FindStringSubmatch(text); m != nil {
		arxivID = m[1]
	}
	doi = source.DOIFrom(text)
	return doi, arxivID
}

// HeuristicFromPDF is the last resort: a record guessed from the document
// itself, for papers that carry no identifier anywhere.
//
// It is always marked low confidence. The intent is to produce something
// filed and findable that the user can correct by hand, not to be right.
func HeuristicFromPDF(path string) *paper.Paper {
	p := &paper.Paper{Type: paper.TypeUnknown}

	info := extract.Info(path)
	if t := strings.TrimSpace(info["Title"]); isPlausibleTitle(t) {
		p.Title = t
	}
	if a := strings.TrimSpace(info["Author"]); a != "" && !isJunkAuthor(a) {
		p.Authors = paper.ParseNameList(a)
	}
	if d := yearRe.FindString(info["CreationDate"]); d != "" {
		p.Year = atoi(d)
	}

	if p.Title == "" {
		if text, err := extract.FirstPage(path); err == nil {
			p.Title = titleFromText(text)
		}
	}
	if p.Title == "" {
		p.Title = "Untitled"
	}
	return p
}

var yearRe = regexp.MustCompile(`(19|20)\d{2}`)

func atoi(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// isPlausibleTitle rejects the placeholder titles that LaTeX toolchains leave
// in document properties, where the "title" is the name of an intermediate file.
func isPlausibleTitle(t string) bool {
	if len(t) < 8 {
		return false
	}
	low := strings.ToLower(t)
	for _, bad := range []string{".dvi", ".tex", ".pdf", ".ps", "untitled", "microsoft word", "document1"} {
		if strings.Contains(low, bad) {
			return false
		}
	}
	return true
}

func isJunkAuthor(a string) bool {
	low := strings.ToLower(strings.TrimSpace(a))
	for _, bad := range []string{"unknown", "user", "administrator", "pdflatex", "latex", "acrobat"} {
		if low == bad || strings.HasPrefix(low, bad) {
			return true
		}
	}
	return false
}

var noiseLine = regexp.MustCompile(`(?i)^\s*(arxiv|doi|issn|isbn|vol\.|volume|journal|proceedings|copyright|\(c\)|©|downloaded|published|received|accepted|www\.|http)`)

// titleFromText takes the first substantial line of a document, skipping the
// publisher furniture that precedes it.
func titleFromText(text string) string {
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if len(line) < 12 || len(line) > 250 || noiseLine.MatchString(line) {
			continue
		}
		if strings.Count(line, " ") < 2 {
			continue
		}
		// Titles frequently wrap; absorb a following line that continues it.
		if i+1 < len(lines) {
			next := strings.TrimSpace(lines[i+1])
			if next != "" && len(next) < 120 && !noiseLine.MatchString(next) &&
				!strings.HasSuffix(line, ".") && len(line) > 40 {
				return tidy(line + " " + next)
			}
		}
		return tidy(line)
	}
	return ""
}
