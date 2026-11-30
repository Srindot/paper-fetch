package citations

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchBuildsBothLists(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.String())
		switch {
		case strings.HasPrefix(r.URL.Path, "/works/doi:"):
			w.Write([]byte(`{"id":"https://openalex.org/W1","referenced_works":["https://openalex.org/W2","https://openalex.org/W3"],"cited_by_count":1}`))
		case strings.Contains(r.URL.RawQuery, "openalex%3AW2%7CW3"):
			w.Write([]byte(`{"results":[
				{"id":"https://openalex.org/W2","title":"Q-learning","publication_year":1992,"doi":"https://doi.org/10.1007/bf00992698","cited_by_count":9000,
				 "authorships":[{"author":{"display_name":"Christopher Watkins"}},{"author":{"display_name":"Peter Dayan"}}],
				 "primary_location":{"source":{"display_name":"Machine Learning"}}},
				{"id":"https://openalex.org/W3","title":null,"display_name":"Untitled preprint","cited_by_count":3,"authorships":[],"primary_location":null}]}`))
		case strings.Contains(r.URL.RawQuery, "cites%3AW1"):
			w.Write([]byte(`{"results":[{"id":"https://openalex.org/W9","title":"A survey","publication_year":2025,"authorships":[{"author":{"display_name":"A. Author"}}]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	base = srv.URL

	s, err := Fetch("", "2408.07712")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked[0], "10.48550") {
		t.Errorf("an arXiv paper should be looked up by arXiv's DOI: %s", asked[0])
	}
	if s.ID != "W1" || len(s.References) != 2 || len(s.CitedBy) != 1 {
		t.Fatalf("set = %+v", s)
	}
	q := s.References[0]
	if q.Title != "Q-learning" || q.Year != 1992 || q.DOI != "10.1007/bf00992698" ||
		q.Venue != "Machine Learning" || len(q.Authors) != 2 {
		t.Errorf("first reference = %+v", q)
	}
	if s.References[1].Title != "Untitled preprint" {
		t.Errorf("a missing title should fall back to the display name: %+v", s.References[1])
	}
}

func TestNoIdentifier(t *testing.T) {
	if _, err := Fetch("", ""); err != ErrNoIdentifier {
		t.Errorf("err = %v", err)
	}
}

func TestCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	in := &Set{ID: "W1", References: []Work{{Title: "Q-learning", Authors: []string{"C. Watkins"}}}}
	if err := Save(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := Load(dir)
	if err != nil || out.ID != "W1" || out.References[0].Authors[0] != "C. Watkins" {
		t.Fatalf("round trip: %+v %v", out, err)
	}
}

func TestListUnfoldsOneDirectionAndCaches(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case r.URL.Path == "/works/W7":
			w.Write([]byte(`{"id":"https://openalex.org/W7","referenced_works":["https://openalex.org/W8"]}`))
		case strings.Contains(r.URL.RawQuery, "openalex%3AW8"):
			w.Write([]byte(`{"results":[{"id":"https://openalex.org/W8","title":"Dynamic inflow","publication_year":1988}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	base = srv.URL
	cache := t.TempDir()

	got, err := List("W7", References, cache)
	if err != nil || len(got) != 1 || got[0].Title != "Dynamic inflow" {
		t.Fatalf("list = %+v %v", got, err)
	}
	before := calls
	if again, err := List("https://openalex.org/W7", References, cache); err != nil || len(again) != 1 {
		t.Fatalf("cached list = %+v %v", again, err)
	}
	if calls != before {
		t.Errorf("a cached branch went back to the network (%d → %d calls)", before, calls)
	}
}

func TestLinkPrefersDOI(t *testing.T) {
	if got := (Work{DOI: "10.1/x", ID: "W1"}).Link(); got != "https://doi.org/10.1/x" {
		t.Errorf("link = %q", got)
	}
	if got := (Work{ID: "W1"}).Link(); got != "https://openalex.org/W1" {
		t.Errorf("link without DOI = %q", got)
	}
}

func TestAuthorsAndTheirPapers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/works/W1":
			w.Write([]byte(`{"id":"https://openalex.org/W1","authorships":[
				{"author":{"id":"https://openalex.org/A1","display_name":"Yewei Huang"},"institutions":[{"display_name":"Stevens Institute of Technology"}]},
				{"author":{"id":"https://openalex.org/A2","display_name":"Brendan Englot"},"institutions":[]}]}`))
		case r.URL.Path == "/authors" && q.Get("filter") == "openalex:A1|A2":
			w.Write([]byte(`{"results":[{"id":"https://openalex.org/A2","works_count":120,"cited_by_count":4000},
				{"id":"https://openalex.org/A1","works_count":9,"cited_by_count":300}]}`))
		case r.URL.Path == "/works" && q.Get("filter") == "author.id:A1":
			if q.Get("sort") != "cited_by_count:desc" {
				t.Errorf("sort = %q", q.Get("sort"))
			}
			w.Write([]byte(`{"results":[{"id":"https://openalex.org/W1","title":"DiSCo-SLAM","publication_year":2022},
				{"id":"https://openalex.org/W5","title":"Another one","publication_year":2024}]}`))
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	base = srv.URL

	as, err := AuthorsOf("W1")
	if err != nil {
		t.Fatal(err)
	}
	if len(as) != 2 || as[0].Name != "Yewei Huang" || as[0].Works != 9 || as[0].Institution != "Stevens Institute of Technology" ||
		as[1].Works != 120 || as[1].Cited != 4000 {
		t.Fatalf("authors = %+v", as)
	}
	if as[0].Link() != "https://openalex.org/A1" {
		t.Errorf("link = %s", as[0].Link())
	}

	cache := t.TempDir()
	ws, err := List("A1", ByAuthor, cache)
	if err != nil || len(ws) != 2 || ws[0].Title != "DiSCo-SLAM" {
		t.Fatalf("works = %+v, %v", ws, err)
	}
	srv.Close() // a second look comes from the cache
	if ws, err := List("A1", ByAuthor, cache); err != nil || len(ws) != 2 {
		t.Errorf("cached works = %+v, %v", ws, err)
	}
}

func TestSearchFindsPapersAndResearchersWithTheirRecord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("search") != "brendan englot" {
			t.Errorf("search = %q", q.Get("search"))
		}
		switch r.URL.Path {
		case "/works":
			w.Write([]byte(`{"meta":{"count":120},"results":[{"id":"https://openalex.org/W1","title":"Sampling-based belief space planning","publication_year":2019,"cited_by_count":40}]}`))
		case "/authors":
			w.Write([]byte(`{"meta":{"count":1},"results":[{"id":"https://openalex.org/A5044251670","display_name":"Brendan Englot",
				"orcid":"https://orcid.org/0000-0002-7966-2917","works_count":109,"cited_by_count":9986,
				"summary_stats":{"2yr_mean_citedness":3.5,"h_index":33,"i10_index":65},
				"last_known_institutions":[{"display_name":"Stevens Institute of Technology","country_code":"US"}],
				"topics":[{"display_name":"Robotics and Sensor-Based Localization"},{"display_name":"Underwater Vehicles"}],
				"counts_by_year":[{"year":2025,"works_count":9,"cited_by_count":1400},{"year":2024,"works_count":11,"cited_by_count":1300}]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	base = srv.URL

	ws, n, err := SearchWorks("brendan englot")
	if err != nil || n != 120 || len(ws) != 1 || ws[0].Title != "Sampling-based belief space planning" {
		t.Fatalf("works = %+v, %d, %v", ws, n, err)
	}
	as, n, err := SearchAuthors("brendan englot")
	if err != nil || n != 1 || len(as) != 1 {
		t.Fatalf("authors = %+v, %d, %v", as, n, err)
	}
	a := as[0]
	if a.ID != "A5044251670" || a.HIndex != 33 || a.I10 != 65 || a.Works != 109 || a.Cited != 9986 ||
		a.MeanCited2y != 3.5 || a.ORCID != "0000-0002-7966-2917" || a.Institution != "Stevens Institute of Technology" ||
		a.Country != "US" || len(a.Topics) != 2 {
		t.Errorf("record = %+v", a)
	}
	if len(a.Years) != 2 || a.Years[0].Year != 2024 {
		t.Errorf("years should be oldest first: %+v", a.Years)
	}
}
