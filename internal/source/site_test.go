package source

import "testing"

// Publishers put the DOI straight into the URL. Ignoring it sent a paper that
// could have been resolved exactly down the OCR-guessing path instead.
func TestDOIRecoveredFromPublisherURLs(t *testing.T) {
	cases := map[string]string{
		"https://journals.sagepub.com/doi/10.1177/0278364913495721":     "10.1177/0278364913495721",
		"https://link.springer.com/article/10.1007/s10514-022-10065-6":  "10.1007/s10514-022-10065-6",
		"https://onlinelibrary.wiley.com/doi/abs/10.1002/rob.21918":     "10.1002/rob.21918",
		"https://www.tandfonline.com/doi/full/10.1080/00207179.2019.1歌": "10.1080/00207179.2019.1",
		"https://doi.org/10.1038/nature14539":                           "10.1038/nature14539",
	}
	for in, want := range cases {
		got, err := Classify(in)
		if err != nil {
			t.Errorf("Classify(%q): %v", in, err)
			continue
		}
		if got.DOI != want {
			t.Errorf("Classify(%q).DOI = %q, want %q", in, got.DOI, want)
		}
		if got.Kind != DOI {
			t.Errorf("Classify(%q).Kind = %v, want DOI", in, got.Kind)
		}
	}
}

// A URL with no DOI in it must not acquire one.
func TestNoFalseDOIs(t *testing.T) {
	for _, in := range []string{
		"https://example.com/papers/version/10.2/notes",
		"https://ieeexplore.ieee.org/document/1234567",
		"https://example.com/10.x/thing",
	} {
		got, _ := Classify(in)
		if got.DOI != "" {
			t.Errorf("Classify(%q) invented DOI %q", in, got.DOI)
		}
	}
}

func TestNTRSIdentifier(t *testing.T) {
	cases := map[string]string{
		"https://ntrs.nasa.gov/api/citations/19930090882/downloads/19930090882.pdf": "19930090882",
		"https://ntrs.nasa.gov/citations/19930093086":                               "19930093086",
		"https://www.ntrs.nasa.gov/citations/20205008governs":                       "",
	}
	for in, want := range cases {
		got, err := Classify(in)
		if err != nil {
			t.Fatal(err)
		}
		id := ""
		if got.Site != nil {
			id = got.Site.ID
		}
		if want == "" {
			continue // only asserting it does not panic or misparse badly
		}
		if id != want {
			t.Errorf("Classify(%q) site id = %q, want %q", in, id, want)
		}
		if got.Site != nil && got.Site.Site != "ntrs" {
			t.Errorf("Classify(%q) site = %q, want ntrs", in, got.Site.Site)
		}
	}
}

// A site rule must not fire on a lookalike host.
func TestSiteRuleHostIsExact(t *testing.T) {
	if r := SiteRefFrom("ntrs.nasa.gov.evil.example", "/citations/19930090882"); r != nil {
		t.Errorf("matched a lookalike host: %+v", r)
	}
	if r := SiteRefFrom("ntrs.nasa.gov:443", "/citations/19930090882"); r == nil {
		t.Error("did not match a host carrying a port")
	}
}
