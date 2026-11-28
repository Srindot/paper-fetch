// Package bib produces the BibTeX entry for a paper.
//
// The entry is retrieved from an authority wherever possible rather than
// assembled here. Publishers and arXiv both serve correct BibTeX through
// content negotiation, which carries the journal, volume, pages and publisher
// that a hand-built entry would omit, and gets the escaping right.
package bib

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/paper"
	"github.com/srindot/paper-fetch/internal/resolve"
)

// For returns a BibTeX entry, preferring an authoritative one.
func For(p *paper.Paper) (entry string, from string) {
	if p.DOI != "" {
		if s, err := fromDOI(p.DOI); err == nil {
			return rekey(s, p.CiteKey()), "doi.org"
		}
	}
	if p.ArxivID != "" {
		if s, err := resolve.ArxivBibTeX(p.ArxivID); err == nil {
			return rekey(s, p.CiteKey()), "arxiv.org"
		}
	}
	return Generate(p), "generated"
}

// fromDOI asks doi.org for BibTeX via content negotiation.
func fromDOI(doi string) (string, error) {
	b, err := fetch.GetBytes("https://doi.org/"+doi, "application/x-bibtex")
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(b))
	if !strings.HasPrefix(s, "@") {
		return "", fmt.Errorf("doi.org did not return bibtex")
	}
	return s, nil
}

var keyRe = regexp.MustCompile(`^(@\w+\s*\{)[^,]*,`)

// rekey replaces the upstream citation key with our own, so keys are
// predictable across the library regardless of which authority supplied them.
func rekey(entry, key string) string {
	if key == "" {
		return entry
	}
	return keyRe.ReplaceAllString(entry, "${1}"+key+",")
}

// Generate builds an entry from the record. Used only when no authority has
// one, which in practice means documents with no identifier at all.
func Generate(p *paper.Paper) string {
	var b strings.Builder
	fmt.Fprintf(&b, "@%s{%s,\n", entryType(p), p.CiteKey())

	field := func(name, value string) {
		if strings.TrimSpace(value) == "" {
			return
		}
		fmt.Fprintf(&b, "  %-9s = {%s},\n", name, escape(value))
	}

	// The title is wrapped in an extra pair of braces so that BibTeX styles do
	// not lowercase acronyms such as BERT or GAN.
	if p.Title != "" {
		fmt.Fprintf(&b, "  %-9s = {{%s}},\n", "title", escape(p.Title))
	}
	field("author", p.BibAuthors())
	if p.Year > 0 {
		fmt.Fprintf(&b, "  %-9s = {%d},\n", "year", p.Year)
	}
	field("journal", p.Journal)
	field("volume", p.Volume)
	field("number", p.Issue)
	field("pages", p.Pages)
	field("publisher", p.Publisher)
	field("doi", p.DOI)
	if p.ArxivID != "" {
		field("eprint", p.ArxivID)
		field("archivePrefix", "arXiv")
	}
	field("url", p.URL)

	s := strings.TrimSuffix(b.String(), ",\n") + "\n}\n"
	return s
}

func entryType(p *paper.Paper) string {
	switch p.Type {
	case paper.TypeConference:
		return "inproceedings"
	case paper.TypePreprint:
		return "misc"
	case paper.TypeThesis:
		return "phdthesis"
	case paper.TypeReport:
		return "techreport"
	case paper.TypeChapter:
		return "incollection"
	case paper.TypeArticle:
		return "article"
	}
	return "misc"
}

// escape protects the characters that are syntax in LaTeX. Without this a
// title containing an ampersand produces a .bib file that will not compile.
var escaper = strings.NewReplacer(
	`\`, `\textbackslash{}`,
	`&`, `\&`,
	`%`, `\%`,
	`$`, `\$`,
	`#`, `\#`,
	`_`, `\_`,
	`~`, `\textasciitilde{}`,
	`^`, `\textasciicircum{}`,
)

func escape(s string) string {
	// Braces are left alone: they are how callers protect capitalisation.
	return escaper.Replace(s)
}
