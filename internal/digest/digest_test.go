package digest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const feed = `<?xml version='1.0' encoding='UTF-8'?>
<feed xmlns:arxiv="http://arxiv.org/schemas/atom" xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>http://arxiv.org/abs/2611.00001v2</id>
    <title>Inflow Modelling for
      Helicopter Rotors</title>
    <summary>We revisit Glauert inflow for a single rotor in forward flight.</summary>
    <published>2026-11-25T18:00:00Z</published>
    <author><name>Marjan Dodic</name></author>
    <category term="physics.flu-dyn"/><category term="eess.SY"/>
    <arxiv:primary_category term="physics.flu-dyn"/>
  </entry>
  <entry>
    <id>http://arxiv.org/abs/2611.00002v1</id>
    <title>Large Language Models for Recipes</title>
    <summary>We fine-tune a language model on cooking recipes.</summary>
    <published>2026-11-25T17:00:00Z</published>
    <author><name>Someone Else</name></author>
    <category term="cs.CL"/>
    <arxiv:primary_category term="cs.CL"/>
  </entry>
  <entry>
    <id>http://arxiv.org/abs/2611.00003v1</id>
    <title>An old one</title>
    <summary>Submitted a week earlier.</summary>
    <published>2026-11-18T10:00:00Z</published>
    <author><name>A. B</name></author>
    <arxiv:primary_category term="cs.RO"/>
  </entry>
</feed>`

func TestFetchParsesAndKeepsTheNewestDays(t *testing.T) {
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RawQuery
		w.Write([]byte(feed))
	}))
	defer srv.Close()
	apiBase = srv.URL

	es, err := Fetch([]string{"cs.RO", "eess.SY"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asked, "cat%3Acs.RO+OR+cat%3Aeess.SY") {
		t.Errorf("query = %s", asked)
	}
	if len(es) != 2 {
		t.Fatalf("entries = %d, want the two from the newest days", len(es))
	}
	e := es[0]
	if e.ID != "2611.00001" || e.Title != "Inflow Modelling for Helicopter Rotors" ||
		e.Primary != "physics.flu-dyn" || len(e.Categories) != 2 || e.Authors[0] != "Marjan Dodic" {
		t.Errorf("entry = %+v", e)
	}
	if e.Link() != "https://arxiv.org/abs/2611.00001" {
		t.Errorf("link = %s", e.Link())
	}
}

func TestRankPutsWhatResemblesYourLibraryFirst(t *testing.T) {
	es := []Entry{
		{ID: "b", Title: "Large Language Models for Recipes", Abstract: "We fine-tune a language model on cooking recipes."},
		{ID: "a", Title: "Inflow Modelling for Helicopter Rotors", Abstract: "Glauert inflow for a rotor in forward flight.",
			Authors: []string{"M. Dodic"}},
	}
	p := NewProfile([]Doc{{
		Title:    "Numerical Analysis of Glauert Inflow Formula for Single-Rotor Helicopter",
		Tags:     []string{"rotor", "inflow"},
		Keywords: []string{"helicopter aerodynamics"},
		Authors:  []string{"Marjan Dodic"},
	}})
	got := p.Rank(es)
	if got[0].ID != "a" || got[0].Score != 1 {
		t.Fatalf("ranking = %+v", got)
	}
	if got[1].Score >= 0.2 {
		t.Errorf("an unrelated paper scored %.2f", got[1].Score)
	}
	if got[0].Author != "Marjan Dodic" {
		t.Errorf("author match = %q", got[0].Author)
	}
	why := strings.Join(got[0].Why, ",")
	if !strings.Contains(why, "inflow") {
		t.Errorf("why = %q, want it to name inflow", why)
	}
}

func TestTermsMakePhrasesAndDropNoise(t *testing.T) {
	got := strings.Join(terms("Model Predictive Control of the Rotors, 2024"), "|")
	for _, want := range []string{"predictive|predictive control", "control", "rotor"} {
		if !strings.Contains(got, want) {
			t.Errorf("terms = %q, missing %q", got, want)
		}
	}
	if strings.Contains(got, "2024") || strings.Contains(got, "|the") {
		t.Errorf("terms kept noise: %q", got)
	}
}

func TestCacheIsReusedUntilStale(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Write([]byte(feed))
	}))
	defer srv.Close()
	apiBase = srv.URL
	dir := t.TempDir()

	for i := 0; i < 2; i++ {
		if _, _, err := Cached(dir, []string{"cs.RO"}, time.Hour, false); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Errorf("fetched %d times, want once", calls)
	}
	Cached(dir, []string{"cs.RO"}, time.Hour, true)
	if calls != 2 {
		t.Errorf("refresh did not fetch")
	}
}

func TestAuthorsMustShareFirstNames(t *testing.T) {
	p := NewProfile([]Doc{{Authors: []string{"Yewei Huang", "Marjan Dodic"}}})
	for name, want := range map[string]string{
		"Yangyu Huang":  "",            // same initial and surname, different person
		"Yewei Huang":   "Yewei Huang", // the same person
		"Y. Huang":      "Yewei Huang", // abbreviated: the initial will do
		"M. Dodic":      "Marjan Dodic",
		"Dodic, Marjan": "Marjan Dodic",
		"Marko Dodic":   "",
	} {
		if got := p.savedAuthor(name); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

// A listing longer than one page is read until it reaches back past the
// window, and no further.
func TestFetchPagesUntilTheWindowIsCovered(t *testing.T) {
	defer func(ps, mp int, p time.Duration) { pageSize, maxPages, pause = ps, mp, p }(pageSize, maxPages, pause)
	pageSize, maxPages, pause = 10, 20, 0

	newest := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	var starts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := r.URL.Query().Get("start")
		starts = append(starts, start)
		n := 0
		fmt.Sscan(start, &n)
		var b strings.Builder
		b.WriteString(`<feed xmlns="http://www.w3.org/2005/Atom">`)
		for i := n; i < n+10; i++ { // one paper every three hours, without end
			at := newest.Add(-time.Duration(i) * 3 * time.Hour)
			fmt.Fprintf(&b, `<entry><id>http://arxiv.org/abs/2611.%05dv1</id><title>Paper %d</title>
				<published>%s</published></entry>`, i, i, at.Format(time.RFC3339))
		}
		b.WriteString(`</feed>`)
		w.Write([]byte(b.String()))
	}))
	defer srv.Close()
	apiBase = srv.URL

	es, err := Fetch([]string{"cs.RO"})
	if err != nil {
		t.Fatal(err)
	}
	// Two days at one every three hours is 17 papers (both ends included).
	if len(es) != 17 {
		t.Errorf("entries = %d, want the 17 inside two days", len(es))
	}
	if len(starts) != 2 || starts[1] != "10" {
		t.Errorf("pages asked = %v, want two", starts)
	}
}
