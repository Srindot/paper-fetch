package resolve

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/paper"
)

type crossrefEnvelope struct {
	Message crossrefWork `json:"message"`
}

type crossrefSearch struct {
	Message struct {
		Items []crossrefWork `json:"items"`
	} `json:"message"`
}

type crossrefWork struct {
	DOI       string   `json:"DOI"`
	Type      string   `json:"type"`
	Title     []string `json:"title"`
	Abstract  string   `json:"abstract"`
	Publisher string   `json:"publisher"`
	Container []string `json:"container-title"`
	Volume    string   `json:"volume"`
	Issue     string   `json:"issue"`
	Page      string   `json:"page"`
	URL       string   `json:"URL"`
	Score     float64  `json:"score"`
	Author    []struct {
		Given    string `json:"given"`
		Family   string `json:"family"`
		Name     string `json:"name"`
		Suffix   string `json:"suffix"`
		Sequence string `json:"sequence"`
	} `json:"author"`
	Issued struct {
		DateParts [][]int `json:"date-parts"`
	} `json:"issued"`
}

// Crossref resolves a DOI to a bibliographic record.
func Crossref(doi string) (*paper.Paper, error) {
	u := "https://api.crossref.org/works/" + url.PathEscape(doi)
	body, err := fetch.GetBytes(u, "application/json")
	if err != nil {
		return nil, err
	}
	var env crossrefEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("crossref: %w", err)
	}
	p := crossrefToPaper(env.Message)
	if p == nil {
		return nil, fmt.Errorf("crossref: no usable record for %s", doi)
	}
	return p, nil
}

// CrossrefSearch finds a record from bibliographic text when no identifier is
// printed anywhere in the document. Crossref supports this because reference
// matching is one of its core jobs.
//
// The result is a guess, so callers must mark it as lower confidence.
func CrossrefSearch(query string) (*paper.Paper, float64, error) {
	q := url.Values{}
	q.Set("query.bibliographic", truncate(query, 500))
	q.Set("rows", "1")
	q.Set("select", "DOI,title,author,issued,container-title,type,volume,issue,page,publisher,URL,abstract,score")

	body, err := fetch.GetBytes("https://api.crossref.org/works?"+q.Encode(), "application/json")
	if err != nil {
		return nil, 0, err
	}
	var res crossrefSearch
	if err := json.Unmarshal(body, &res); err != nil {
		return nil, 0, fmt.Errorf("crossref: %w", err)
	}
	if len(res.Message.Items) == 0 {
		return nil, 0, fmt.Errorf("crossref: no match")
	}
	item := res.Message.Items[0]
	p := crossrefToPaper(item)
	if p == nil {
		return nil, 0, fmt.Errorf("crossref: unusable match")
	}
	return p, item.Score, nil
}

func crossrefToPaper(w crossrefWork) *paper.Paper {
	if len(w.Title) == 0 || strings.TrimSpace(w.Title[0]) == "" {
		return nil
	}
	p := &paper.Paper{
		ID:        "doi:" + w.DOI,
		Type:      crossrefType(w.Type),
		Title:     tidy(w.Title[0]),
		DOI:       w.DOI,
		URL:       w.URL,
		Volume:    w.Volume,
		Issue:     w.Issue,
		Pages:     w.Page,
		Publisher: w.Publisher,
		Abstract:  stripJATS(w.Abstract),
	}
	if len(w.Container) > 0 {
		p.Journal = tidy(w.Container[0])
	}
	for _, a := range w.Author {
		switch {
		case a.Family != "" || a.Given != "":
			p.Authors = append(p.Authors, paper.Author{
				Given: strings.TrimSpace(a.Given), Family: strings.TrimSpace(a.Family),
				Suffix: strings.TrimSpace(a.Suffix),
			})
		case a.Name != "":
			// Crossref uses "name" for consortia and group authors.
			p.Authors = append(p.Authors, paper.Author{Literal: strings.TrimSpace(a.Name)})
		}
	}
	if len(w.Issued.DateParts) > 0 && len(w.Issued.DateParts[0]) > 0 {
		p.Year = w.Issued.DateParts[0][0]
	}
	return p
}

func crossrefType(t string) string {
	switch t {
	case "journal-article":
		return paper.TypeArticle
	case "proceedings-article":
		return paper.TypeConference
	case "posted-content":
		return paper.TypePreprint
	case "book-chapter":
		return paper.TypeChapter
	case "dissertation":
		return paper.TypeThesis
	case "report":
		return paper.TypeReport
	case "":
		return paper.TypeUnknown
	}
	return paper.TypeArticle
}
