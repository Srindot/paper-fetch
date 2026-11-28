package resolve

import (
	"encoding/xml"
	"fmt"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/paper"
)

// arXiv is never scraped. It publishes an API for metadata, a BibTeX endpoint,
// the original typesetting source and semantic HTML, which is why it is treated
// as its own resolver rather than as a website.

type atomFeed struct {
	Entries []atomEntry `xml:"entry"`
}

type atomEntry struct {
	ID        string `xml:"id"`
	Title     string `xml:"title"`
	Summary   string `xml:"summary"`
	Published string `xml:"published"`
	Updated   string `xml:"updated"`
	DOI       string `xml:"doi"`
	Journal   string `xml:"journal_ref"`
	Authors   []struct {
		Name string `xml:"name"`
	} `xml:"author"`
	Categories []struct {
		Term string `xml:"term,attr"`
	} `xml:"category"`
}

// Arxiv fetches metadata for an arXiv identifier.
func Arxiv(id string) (*paper.Paper, error) {
	url := "http://export.arxiv.org/api/query?id_list=" + id + "&max_results=1"
	body, err := fetch.GetBytes(url, "application/atom+xml")
	if err != nil {
		return nil, err
	}

	var feed atomFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, fmt.Errorf("arxiv: parsing response: %w", err)
	}
	if len(feed.Entries) == 0 {
		return nil, fmt.Errorf("arxiv: no entry for %s", id)
	}
	e := feed.Entries[0]
	if strings.TrimSpace(e.Title) == "" {
		return nil, fmt.Errorf("arxiv: empty entry for %s", id)
	}

	p := &paper.Paper{
		ID:       "arxiv:" + id,
		Type:     paper.TypePreprint,
		Title:    tidy(e.Title),
		Abstract: tidy(e.Summary),
		ArxivID:  id,
		URL:      "https://arxiv.org/abs/" + id,
		DOI:      strings.TrimSpace(e.DOI),
		Journal:  strings.TrimSpace(e.Journal),
	}
	if p.Journal != "" {
		p.Type = paper.TypeArticle
	}

	// Authors arrive one element at a time and are kept that way. There is no
	// point at which this list becomes a string and has to be split again.
	for _, a := range e.Authors {
		if n := strings.TrimSpace(a.Name); n != "" {
			p.Authors = append(p.Authors, paper.ParseName(n))
		}
	}

	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(e.Published)); err == nil {
		p.Year = t.Year()
	}
	for _, c := range e.Categories {
		if c.Term != "" {
			p.Tags = append(p.Tags, "arxiv:"+c.Term)
			break // the primary category is enough; the rest is noise
		}
	}
	return p, nil
}

// ArxivBibTeX fetches arXiv's own BibTeX entry.
func ArxivBibTeX(id string) (string, error) {
	b, err := fetch.GetBytes("https://arxiv.org/bibtex/"+id, "text/plain")
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(b))
	if !strings.HasPrefix(s, "@") {
		return "", fmt.Errorf("arxiv: unexpected bibtex response")
	}
	return s, nil
}
