// Package resolve turns an identifier into an authoritative bibliographic
// record.
//
// Resolvers are keyed on identifiers and talk to stable public APIs. There are
// only a handful of identifier systems that matter, and they do not change when
// a publisher redesigns its website — which is what separates this package from
// anything that parses page markup.
package resolve

import (
	"fmt"
	"io"

	"github.com/srindot/paper-fetch/internal/paper"
	"github.com/srindot/paper-fetch/internal/source"
)

// Result carries the record plus how it was obtained, so that low-confidence
// entries can be found and corrected later rather than silently trusted.
type Result struct {
	Paper      *paper.Paper
	From       string
	Confidence paper.Confidence
}

// Options controls the chain.
type Options struct {
	// PDFPath, when set, allows identifier recovery from the document itself.
	PDFPath string
	// Log receives a line per resolution step.
	Log io.Writer
}

func (o Options) logf(format string, args ...any) {
	if o.Log != nil {
		fmt.Fprintf(o.Log, format+"\n", args...)
	}
}

// Resolve walks the identifier chain, cheapest and most reliable first.
//
//  1. an arXiv identifier we already hold
//  2. a DOI we already hold
//  3. an identifier a known site published in its own URL
//  4. an identifier printed inside the PDF, which then re-enters at step 1 or 2
//  5. a fuzzy bibliographic search against Crossref
//  6. whatever can be guessed from the document, marked low confidence
//
// OpenAlex is consulted at the end for anything still missing, chiefly the
// abstract.
func Resolve(src source.Source, opt Options) (*Result, error) {
	if src.ArxivID != "" {
		opt.logf("resolving arXiv %s", src.ArxivID)
		if p, err := Arxiv(src.ArxivID); err == nil {
			return finish(&Result{p, "arxiv", paper.High}, opt), nil
		} else {
			opt.logf("  arXiv lookup failed: %v", err)
		}
	}

	if src.DOI != "" {
		opt.logf("resolving DOI %s", src.DOI)
		if p, err := Crossref(src.DOI); err == nil {
			return finish(&Result{p, "crossref", paper.High}, opt), nil
		} else {
			opt.logf("  Crossref lookup failed: %v", err)
		}
	}

	// An identifier the site published in its own URL. This runs before the
	// document is read, because a scanned report OCRs into nonsense while its
	// catalogue number resolves perfectly.
	if src.Site != nil {
		opt.logf("resolving %s %s", src.Site.Site, src.Site.ID)
		if p, err := resolveSite(*src.Site); err == nil {
			return finish(&Result{p, src.Site.Site, paper.High}, opt), nil
		} else {
			opt.logf("  %s lookup failed: %v", src.Site.Site, err)
		}
	}

	if opt.PDFPath != "" {
		doi, arxivID := IdentifiersFromPDF(opt.PDFPath)
		if arxivID != "" && arxivID != src.ArxivID {
			opt.logf("found arXiv %s printed in the document", arxivID)
			if p, err := Arxiv(arxivID); err == nil {
				return finish(&Result{p, "arxiv (id from pdf)", paper.High}, opt), nil
			}
		}
		if doi != "" && doi != src.DOI {
			opt.logf("found DOI %s printed in the document", doi)
			if p, err := Crossref(doi); err == nil {
				return finish(&Result{p, "crossref (doi from pdf)", paper.High}, opt), nil
			}
		}

		// Nothing is printed. Ask Crossref to match the opening text.
		if text, err := firstPageText(opt.PDFPath); err == nil && text != "" {
			opt.logf("no identifier found; trying a bibliographic search")
			if p, score, err := CrossrefSearch(text); err == nil && score > 60 {
				opt.logf("  matched %q (score %.0f)", p.Title, score)
				return finish(&Result{p, "crossref (title match)", paper.Medium}, opt), nil
			}
		}

		opt.logf("falling back to reading the document itself")
		p := HeuristicFromPDF(opt.PDFPath)
		if src.URL != "" {
			p.URL = src.URL
		}
		return finish(&Result{p, "pdf heuristics", paper.Low}, opt), nil
	}

	return nil, fmt.Errorf("could not resolve %s and no document to inspect", src.Raw)
}

// finish fills remaining gaps from OpenAlex and settles the record's identity.
func finish(r *Result, opt Options) *Result {
	p := r.Paper

	if p.DOI != "" && (p.Abstract == "" || p.ArxivID == "") {
		if info, err := OpenAlex(p.DOI); err == nil {
			before := p.Abstract
			ApplyOpenAlex(p, info)
			if before == "" && p.Abstract != "" {
				opt.logf("took the abstract from OpenAlex")
			}
			if p.ArxivID != "" && info.ArxivID == p.ArxivID {
				opt.logf("an arXiv copy of this work exists: %s", p.ArxivID)
			}
		}
	}

	switch {
	case p.ID != "":
	case p.DOI != "":
		p.ID = "doi:" + p.DOI
	case p.ArxivID != "":
		p.ID = "arxiv:" + p.ArxivID
	}
	return r
}

// resolveSite dispatches to the authority for a site identifier.
func resolveSite(ref source.SiteRef) (*paper.Paper, error) {
	switch ref.Site {
	case "ntrs":
		return NTRS(ref.ID)
	}
	return nil, fmt.Errorf("no resolver for %s", ref.Site)
}

func firstPageText(path string) (string, error) {
	return firstPageTextFunc(path)
}
