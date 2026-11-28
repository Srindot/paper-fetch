// Package source classifies whatever the user typed into something the rest of
// the program can act on.
//
// Classification is kept separate from fetching because identifiers recovered
// later — from a PDF's text, say — flow back through the same type.
package source

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type Kind int

const (
	Unknown Kind = iota
	LocalPDF
	Arxiv
	DOI
	WebURL
)

func (k Kind) String() string {
	switch k {
	case LocalPDF:
		return "local file"
	case Arxiv:
		return "arXiv"
	case DOI:
		return "DOI"
	case WebURL:
		return "URL"
	}
	return "unknown"
}

// Source is the classified input. At most one identifier field is set by
// Classify; resolvers may fill in others as they learn them.
type Source struct {
	Kind    Kind
	Raw     string
	Path    string   // LocalPDF
	ArxivID string   // Arxiv
	DOI     string   // DOI
	URL     string   // any web input, including the canonical arXiv/DOI URL
	Site    *SiteRef // an identifier a known site published in its own URL
}

var (
	// New-style arXiv identifiers: 2006.11239, optionally versioned.
	arxivNew = regexp.MustCompile(`\b(\d{4}\.\d{4,5})(v\d+)?\b`)
	// Old-style: hep-th/9901001, cs.AI/0012345.
	arxivOld = regexp.MustCompile(`\b([a-z][a-z-]+(?:\.[A-Z]{2})?/\d{7})(v\d+)?\b`)
	// DOIs always begin 10.<registrant>/<suffix>.
	doiRe = regexp.MustCompile(`\b(10\.\d{4,9}/[-._;()/:A-Za-z0-9<>\[\]]+)`)
)

var ErrEmpty = errors.New("no input given")

// Classify decides what the user handed us, without touching the network.
func Classify(in string) (Source, error) {
	in = strings.TrimSpace(in)
	if in == "" {
		return Source{}, ErrEmpty
	}

	if st, err := os.Stat(in); err == nil && !st.IsDir() {
		return Source{Kind: LocalPDF, Raw: in, Path: in}, nil
	}

	if strings.HasPrefix(strings.ToLower(in), "arxiv:") {
		if id := ArxivIDFrom(in); id != "" {
			return Source{Kind: Arxiv, Raw: in, ArxivID: id, URL: ArxivAbsURL(id)}, nil
		}
	}
	if strings.HasPrefix(strings.ToLower(in), "doi:") {
		if d := DOIFrom(in); d != "" {
			return Source{Kind: DOI, Raw: in, DOI: d, URL: "https://doi.org/" + d}, nil
		}
	}

	if u, err := url.Parse(in); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		host := strings.ToLower(u.Host)

		// arXiv identifiers are only trustworthy on arXiv's own hosts. A bare
		// four-digit-dot-five-digit pattern appears in plenty of unrelated URLs.
		if strings.Contains(host, "arxiv.org") || strings.Contains(host, "ar5iv") {
			if id := ArxivIDFrom(u.Path); id != "" {
				return Source{Kind: Arxiv, Raw: in, ArxivID: id, URL: ArxivAbsURL(id)}, nil
			}
		}
		// A DOI in the path, whoever is serving it. Publishers put the DOI
		// straight into the URL — SAGE, Springer, Wiley and Taylor & Francis
		// all do — and the pattern is specific enough to trust anywhere: a
		// path segment beginning "10." followed by a registrant and a slash is
		// not something that occurs by accident.
		if d := DOIFrom(u.Path); d != "" {
			canonical := in
			if strings.Contains(host, "doi.org") {
				canonical = "https://doi.org/" + d
			}
			return Source{Kind: DOI, Raw: in, DOI: d, URL: canonical}, nil
		}

		// Failing that, an identifier a known site publishes in its own URLs.
		if ref := SiteRefFrom(host, u.Path); ref != nil {
			return Source{Kind: WebURL, Raw: in, URL: in, Site: ref}, nil
		}
		return Source{Kind: WebURL, Raw: in, URL: in}, nil
	}

	// A bare identifier typed without a scheme.
	if d := DOIFrom(in); d != "" && strings.HasPrefix(in, "10.") {
		return Source{Kind: DOI, Raw: in, DOI: d, URL: "https://doi.org/" + d}, nil
	}
	if id := ArxivIDFrom(in); id != "" && looksBareArxiv(in) {
		return Source{Kind: Arxiv, Raw: in, ArxivID: id, URL: ArxivAbsURL(id)}, nil
	}

	return Source{Kind: Unknown, Raw: in}, nil
}

func looksBareArxiv(s string) bool {
	s = strings.TrimSpace(s)
	return arxivNew.FindString(s) == s || arxivOld.FindString(s) == s
}

// ArxivIDFrom pulls an arXiv identifier out of text, dropping any version
// suffix so that the same paper resolves to one library entry.
func ArxivIDFrom(s string) string {
	if m := arxivNew.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	if m := arxivOld.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// DOIFrom pulls a DOI out of text. Trailing punctuation is stripped because
// DOIs are routinely printed at the end of a sentence or wrapped in brackets.
func DOIFrom(s string) string {
	m := doiRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	d := strings.TrimRight(m[1], ".,;:)]>'\"")
	// A closing bracket is only junk when it is unmatched.
	for strings.HasSuffix(d, ")") && strings.Count(d, ")") > strings.Count(d, "(") {
		d = strings.TrimSuffix(d, ")")
	}
	return d
}

func ArxivAbsURL(id string) string { return "https://arxiv.org/abs/" + id }
func ArxivPDFURL(id string) string { return "https://arxiv.org/pdf/" + id }

// DownloadURL returns the best URL to fetch bytes from.
func (s Source) DownloadURL() string {
	if s.Kind == Arxiv && s.ArxivID != "" {
		return ArxivPDFURL(s.ArxivID)
	}
	return s.URL
}
