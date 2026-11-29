// Package citations finds what a paper cites and what cites it, from
// OpenAlex (https://openalex.org): an open index of scholarly works, free to
// query, whose reference lists cover publishers that hide theirs from other
// services.
//
// A paper's lists are fetched once and kept beside it as citations.json, so
// browsing them again costs nothing and works offline. Without an API key
// OpenAlex shares a small daily budget per network address; caching keeps a
// library well inside it. A key can be supplied in FETCHPAPER_OPENALEX_KEY.
//
// Only the paper's DOI is sent. Nothing identifying you is.
package citations

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// File is the cache, kept in the paper's library directory.
const File = "citations.json"

// Work is one paper in a list.
type Work struct {
	Title   string   `json:"title"`
	Authors []string `json:"authors,omitempty"`
	Year    int      `json:"year,omitempty"`
	DOI     string   `json:"doi,omitempty"`
	Venue   string   `json:"venue,omitempty"`
	Cited   int      `json:"cited_by_count,omitempty"`
	ID      string   `json:"openalex,omitempty"`
}

// Set is everything known about one paper's citations.
type Set struct {
	ID           string    `json:"openalex"`
	Fetched      time.Time `json:"fetched"`
	References   []Work    `json:"references"`
	CitedBy      []Work    `json:"cited_by"`
	CitedByTotal int       `json:"cited_by_total"`
}

// ErrNoIdentifier means there is nothing to look the paper up by.
var ErrNoIdentifier = errors.New("no DOI or arXiv id to look it up by")

// ErrUnknown means OpenAlex has no record of the paper.
var ErrUnknown = errors.New("OpenAlex has no record of this paper")

// maxCitedBy bounds the "cited by" list: the most cited first, which is the
// part worth reading for a paper cited thousands of times.
const maxCitedBy = 200

var client = &http.Client{Timeout: 25 * time.Second}

var base = "https://api.openalex.org" // a variable so tests can point it elsewhere

// Load returns the cached set for a paper directory, if there is one.
func Load(dir string) (*Set, error) {
	raw, err := os.ReadFile(filepath.Join(dir, File))
	if err != nil {
		return nil, err
	}
	var s Set
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Save writes the set beside the paper, atomically.
func Save(dir string, s *Set) error {
	raw, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "."+File+".tmp")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, File))
}

// Fetch looks a paper up and returns both of its lists.
func Fetch(doi, arxiv string) (*Set, error) {
	doi = strings.TrimSpace(doi)
	if doi == "" && arxiv != "" {
		// arXiv registers a DOI for every preprint.
		doi = "10.48550/arXiv." + arxiv
	}
	if doi == "" {
		return nil, ErrNoIdentifier
	}

	var head struct {
		ID         string   `json:"id"`
		References []string `json:"referenced_works"`
		CitedBy    int      `json:"cited_by_count"`
	}
	err := get("/works/doi:"+url.PathEscape(strings.ToLower(doi)),
		url.Values{"select": {"id,referenced_works,cited_by_count"}}, &head)
	if err != nil {
		return nil, err
	}
	id := shortID(head.ID)
	s := &Set{ID: id, Fetched: time.Now().UTC(), CitedByTotal: head.CitedBy}

	refs, err := works(head.References)
	if err != nil {
		return nil, err
	}
	s.References = refs

	if head.CitedBy > 0 {
		var page workPage
		err := get("/works", url.Values{
			"filter":   {"cites:" + id},
			"sort":     {"cited_by_count:desc"},
			"per-page": {fmt.Sprint(maxCitedBy)},
			"select":   {workFields},
		}, &page)
		if err != nil {
			return nil, err
		}
		for _, w := range page.Results {
			s.CitedBy = append(s.CitedBy, w.work())
		}
	}
	return s, nil
}

const workFields = "id,title,display_name,publication_year,doi,authorships,primary_location,cited_by_count"

type workPage struct {
	Results []rawWork `json:"results"`
}

type rawWork struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	DisplayName string `json:"display_name"`
	Year        int    `json:"publication_year"`
	DOI         string `json:"doi"`
	Cited       int    `json:"cited_by_count"`
	Authorships []struct {
		Author struct {
			Name string `json:"display_name"`
		} `json:"author"`
	} `json:"authorships"`
	Location *struct {
		Source *struct {
			Name string `json:"display_name"`
		} `json:"source"`
	} `json:"primary_location"`
}

func (r rawWork) work() Work {
	w := Work{
		Title: r.Title,
		Year:  r.Year,
		DOI:   strings.TrimPrefix(strings.TrimPrefix(r.DOI, "https://doi.org/"), "http://doi.org/"),
		Cited: r.Cited,
		ID:    shortID(r.ID),
	}
	if w.Title == "" {
		w.Title = r.DisplayName
	}
	for _, a := range r.Authorships {
		if a.Author.Name != "" {
			w.Authors = append(w.Authors, a.Author.Name)
		}
	}
	if r.Location != nil && r.Location.Source != nil {
		w.Venue = r.Location.Source.Name
	}
	return w
}

// works resolves OpenAlex ids to records, fifty to a request. They come back
// most cited first, which is how a reference list is skimmed for what to
// read next.
func works(ids []string) ([]Work, error) {
	var out []Work
	for start := 0; start < len(ids); start += 50 {
		end := min(start+50, len(ids))
		short := make([]string, 0, end-start)
		for _, id := range ids[start:end] {
			short = append(short, shortID(id))
		}
		var page workPage
		err := get("/works", url.Values{
			"filter":   {"openalex:" + strings.Join(short, "|")},
			"per-page": {"50"},
			"select":   {workFields},
		}, &page)
		if err != nil {
			return nil, err
		}
		for _, w := range page.Results {
			out = append(out, w.work())
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Cited > out[j].Cited })
	return out, nil
}

func shortID(id string) string {
	return strings.TrimPrefix(id, "https://openalex.org/")
}

func get(path string, q url.Values, into any) error {
	if key := os.Getenv("FETCHPAPER_OPENALEX_KEY"); key != "" {
		q.Set("api_key", key)
	}
	req, err := http.NewRequest(http.MethodGet, base+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "fetchpaper")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach OpenAlex: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrUnknown
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.New("OpenAlex's free daily budget is used up; try again tomorrow, or set FETCHPAPER_OPENALEX_KEY")
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("OpenAlex answered %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}
