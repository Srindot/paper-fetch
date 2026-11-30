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
	// Authors is filled the first time the authors tab is opened.
	Authors []Author `json:"authors,omitempty"`
}

// Author is one of a paper's authors, as OpenAlex has disambiguated them:
// the id stands for the person, not the name, so two people called Y. Huang
// keep separate lists.
type Author struct {
	Name        string `json:"name"`
	ID          string `json:"openalex"`
	Institution string `json:"institution,omitempty"`
	Works       int    `json:"works_count,omitempty"`
	Cited       int    `json:"cited_by_count,omitempty"`

	// The record, for whoever wants it.
	Country     string      `json:"country,omitempty"`
	ORCID       string      `json:"orcid,omitempty"`
	HIndex      int         `json:"h_index,omitempty"`
	I10         int         `json:"i10_index,omitempty"`
	MeanCited2y float64     `json:"mean_cited_2y,omitempty"` // citations per paper of the last two years
	Topics      []string    `json:"topics,omitempty"`        // what they write about, most first
	Years       []YearCount `json:"years,omitempty"`         // oldest first
}

// YearCount is one year of a researcher's record.
type YearCount struct {
	Year  int `json:"year"`
	Works int `json:"works"`
	Cited int `json:"cited"`
}

// authorFields is what is asked of OpenAlex about a researcher.
const authorFields = "id,display_name,orcid,works_count,cited_by_count,summary_stats,last_known_institutions,topics,counts_by_year"

type rawAuthor struct {
	ID    string `json:"id"`
	Name  string `json:"display_name"`
	ORCID string `json:"orcid"`
	Works int    `json:"works_count"`
	Cited int    `json:"cited_by_count"`
	Stats struct {
		HIndex int     `json:"h_index"`
		I10    int     `json:"i10_index"`
		Mean2y float64 `json:"2yr_mean_citedness"`
	} `json:"summary_stats"`
	Institutions []struct {
		Name    string `json:"display_name"`
		Country string `json:"country_code"`
	} `json:"last_known_institutions"`
	Topics []struct {
		Name string `json:"display_name"`
	} `json:"topics"`
	Years []struct {
		Year  int `json:"year"`
		Works int `json:"works_count"`
		Cited int `json:"cited_by_count"`
	} `json:"counts_by_year"`
}

// fill copies the record onto an author, keeping what is already known.
func (r rawAuthor) fill(a *Author) {
	if a.Name == "" {
		a.Name = r.Name
	}
	if a.ID == "" {
		a.ID = shortID(r.ID)
	}
	a.Works, a.Cited = r.Works, r.Cited
	a.ORCID = strings.TrimPrefix(r.ORCID, "https://orcid.org/")
	a.HIndex, a.I10, a.MeanCited2y = r.Stats.HIndex, r.Stats.I10, r.Stats.Mean2y
	if len(r.Institutions) > 0 {
		if a.Institution == "" {
			a.Institution = r.Institutions[0].Name
		}
		a.Country = r.Institutions[0].Country
	}
	a.Topics = nil
	for i, t := range r.Topics {
		if i == 5 {
			break
		}
		a.Topics = append(a.Topics, t.Name)
	}
	a.Years = nil
	for _, y := range r.Years {
		a.Years = append(a.Years, YearCount{y.Year, y.Works, y.Cited})
	}
	sort.Slice(a.Years, func(i, j int) bool { return a.Years[i].Year < a.Years[j].Year })
}

// Link is the author's OpenAlex profile.
func (a Author) Link() string {
	if a.ID == "" {
		return ""
	}
	return "https://openalex.org/" + a.ID
}

// AuthorsOf lists a paper's authors in byline order, with how much each has
// written. Two requests: the paper's authorships, then the authors' counts.
func AuthorsOf(workID string) ([]Author, error) {
	workID = shortID(workID)
	if workID == "" {
		return nil, ErrUnknown
	}
	var head struct {
		Authorships []struct {
			Author struct {
				ID   string `json:"id"`
				Name string `json:"display_name"`
			} `json:"author"`
			Institutions []struct {
				Name string `json:"display_name"`
			} `json:"institutions"`
		} `json:"authorships"`
	}
	if err := get("/works/"+workID, url.Values{"select": {"id,authorships"}}, &head); err != nil {
		return nil, err
	}
	var out []Author
	var ids []string
	for _, a := range head.Authorships {
		au := Author{Name: a.Author.Name, ID: shortID(a.Author.ID)}
		if len(a.Institutions) > 0 {
			au.Institution = a.Institutions[0].Name
		}
		if au.Name == "" {
			continue
		}
		out = append(out, au)
		if au.ID != "" {
			ids = append(ids, au.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}

	// The record is a nicety; the list is useful without it.
	var page struct {
		Results []rawAuthor `json:"results"`
	}
	for start := 0; start < len(ids); start += 50 {
		end := min(start+50, len(ids))
		if err := get("/authors", url.Values{
			"filter":   {"openalex:" + strings.Join(ids[start:end], "|")},
			"per-page": {"50"},
			"select":   {authorFields},
		}, &page); err != nil {
			break
		}
		for _, r := range page.Results {
			for i := range out {
				if out[i].ID == shortID(r.ID) {
					r.fill(&out[i])
				}
			}
		}
	}
	return out, nil
}

// SearchWorks finds papers on a topic across everything OpenAlex indexes,
// most relevant first, with how many match in all.
func SearchWorks(query string) ([]Work, int, error) {
	var page struct {
		Meta struct {
			Count int `json:"count"`
		} `json:"meta"`
		Results []rawWork `json:"results"`
	}
	err := get("/works", url.Values{
		"search":   {query},
		"per-page": {"50"},
		"select":   {workFields},
	}, &page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Work, 0, len(page.Results))
	for _, w := range page.Results {
		out = append(out, w.work())
	}
	return out, page.Meta.Count, nil
}

// SearchAuthors finds researchers by name, most relevant first, with their
// records.
func SearchAuthors(query string) ([]Author, int, error) {
	var page struct {
		Meta struct {
			Count int `json:"count"`
		} `json:"meta"`
		Results []rawAuthor `json:"results"`
	}
	err := get("/authors", url.Values{
		"search":   {query},
		"per-page": {"25"},
		"select":   {authorFields},
	}, &page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Author, 0, len(page.Results))
	for _, r := range page.Results {
		var a Author
		r.fill(&a)
		out = append(out, a)
	}
	return out, page.Meta.Count, nil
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
	return writeAtomic(filepath.Join(dir, File), raw)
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

// Direction is which way a tree unfolds: towards what a paper cites, or
// towards what cites it.
type Direction int

const (
	References Direction = iota
	CitedBy
	// ByAuthor lists an author's papers: List is then given an author id.
	ByAuthor
)

// maxByAuthor bounds an author's list, most cited first.
const maxByAuthor = 200

func (d Direction) suffix() string {
	switch d {
	case CitedBy:
		return "cited-by"
	case ByAuthor:
		return "works"
	}
	return "references"
}

// List returns one direction of any paper's citations by its OpenAlex id
// (or, for ByAuthor, an author's papers by the author's id),
// owned or not: this is what unfolds a branch of the tree. Results are kept
// in cacheDir, one small file per paper and direction, so a branch opened
// once reopens instantly and offline. Each direction costs one or two
// requests, and only the one asked for is fetched.
func List(id string, d Direction, cacheDir string) ([]Work, error) {
	id = shortID(id)
	if id == "" {
		return nil, ErrUnknown
	}
	file := ""
	if cacheDir != "" {
		file = filepath.Join(cacheDir, id+"."+d.suffix()+".json")
		if raw, err := os.ReadFile(file); err == nil {
			var cached []Work
			if json.Unmarshal(raw, &cached) == nil {
				return cached, nil
			}
		}
	}

	var out []Work
	switch d {
	case References:
		var head struct {
			References []string `json:"referenced_works"`
		}
		if err := get("/works/"+id, url.Values{"select": {"id,referenced_works"}}, &head); err != nil {
			return nil, err
		}
		refs, err := works(head.References)
		if err != nil {
			return nil, err
		}
		out = refs
	case ByAuthor:
		var page workPage
		err := get("/works", url.Values{
			"filter":   {"author.id:" + id},
			"sort":     {"cited_by_count:desc"},
			"per-page": {fmt.Sprint(maxByAuthor)},
			"select":   {workFields},
		}, &page)
		if err != nil {
			return nil, err
		}
		for _, w := range page.Results {
			out = append(out, w.work())
		}
	case CitedBy:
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
			out = append(out, w.work())
		}
	}

	if file != "" {
		if err := os.MkdirAll(cacheDir, 0o755); err == nil {
			if raw, err := json.Marshal(out); err == nil {
				_ = writeAtomic(file, raw)
			}
		}
	}
	return out, nil
}

// Link is where a paper can be found on the web: its DOI if it has one,
// otherwise its OpenAlex page, which links onward to every copy known.
func (w Work) Link() string {
	switch {
	case w.DOI != "":
		return "https://doi.org/" + w.DOI
	case w.ID != "":
		return "https://openalex.org/" + w.ID
	}
	return ""
}

// writeAtomic replaces path with raw through a temporary file of its own, so
// two writers at once cannot interleave in one temporary.
func writeAtomic(path string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := f.Write(raw)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(f.Name(), path)
	}
	if werr != nil {
		os.Remove(f.Name())
	}
	return werr
}
