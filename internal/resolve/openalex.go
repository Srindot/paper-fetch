package resolve

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/paper"
)

type openAlexWork struct {
	Title       string           `json:"title"`
	Year        int              `json:"publication_year"`
	DOI         string           `json:"doi"`
	Type        string           `json:"type"`
	Abstract    map[string][]int `json:"abstract_inverted_index"`
	Authorships []struct {
		Author struct {
			DisplayName string `json:"display_name"`
		} `json:"author"`
	} `json:"authorships"`
	PrimaryLocation struct {
		Source struct {
			DisplayName string `json:"display_name"`
		} `json:"source"`
	} `json:"primary_location"`
	BestOA struct {
		PDFURL     string `json:"pdf_url"`
		LandingURL string `json:"landing_page_url"`
	} `json:"best_oa_location"`
	IDs struct {
		DOI  string `json:"doi"`
		PMID string `json:"pmid"`
		MAG  any    `json:"mag"`
	} `json:"ids"`
	Locations []struct {
		PDFURL     string `json:"pdf_url"`
		LandingURL string `json:"landing_page_url"`
		Source     struct {
			DisplayName string `json:"display_name"`
		} `json:"source"`
	} `json:"locations"`
}

// OpenAlexInfo is the supplementary material OpenAlex can add to a record that
// another resolver already produced.
type OpenAlexInfo struct {
	Abstract string
	ArxivID  string
	OAPDFURL string
	Journal  string
	Year     int
}

// OpenAlex looks a DOI up for the things Crossref does not reliably carry:
// an abstract, and whether an open-access copy of the same work exists.
//
// That second part matters more than it looks. A paywalled publisher DOI
// frequently has an arXiv preprint of the same paper, and finding it turns a
// closed document into one with full typesetting source available.
func OpenAlex(doi string) (*OpenAlexInfo, error) {
	u := "https://api.openalex.org/works/doi:" + url.PathEscape(doi)
	body, err := fetch.GetBytes(u, "application/json")
	if err != nil {
		return nil, err
	}
	var w openAlexWork
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("openalex: %w", err)
	}

	info := &OpenAlexInfo{
		Abstract: reconstructAbstract(w.Abstract),
		Journal:  w.PrimaryLocation.Source.DisplayName,
		Year:     w.Year,
		OAPDFURL: w.BestOA.PDFURL,
	}

	// Look through every recorded location for an arXiv copy.
	for _, loc := range w.Locations {
		if id := arxivFromURL(loc.LandingURL); id != "" {
			info.ArxivID = id
			break
		}
		if id := arxivFromURL(loc.PDFURL); id != "" {
			info.ArxivID = id
			break
		}
	}
	return info, nil
}

func arxivFromURL(u string) string {
	if u == "" || !strings.Contains(strings.ToLower(u), "arxiv.org") {
		return ""
	}
	return arxivIDRe.FindString(u)
}

// reconstructAbstract rebuilds prose from OpenAlex's inverted index, which
// stores each word with the positions it occupies.
func reconstructAbstract(idx map[string][]int) string {
	if len(idx) == 0 {
		return ""
	}
	type wordAt struct {
		pos  int
		word string
	}
	var all []wordAt
	for w, positions := range idx {
		for _, p := range positions {
			all = append(all, wordAt{p, w})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].pos < all[j].pos })

	words := make([]string, 0, len(all))
	for _, w := range all {
		words = append(words, w.word)
	}
	return tidy(strings.Join(words, " "))
}

// ApplyOpenAlex fills gaps in a record without overwriting anything already
// known from a more precise source.
func ApplyOpenAlex(p *paper.Paper, info *OpenAlexInfo) {
	if p.Abstract == "" {
		p.Abstract = info.Abstract
	}
	if p.Journal == "" {
		p.Journal = info.Journal
	}
	if p.Year == 0 {
		p.Year = info.Year
	}
	if p.ArxivID == "" {
		p.ArxivID = info.ArxivID
	}
}
