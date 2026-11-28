package source

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		in    string
		kind  Kind
		arxiv string
		doi   string
	}{
		{"https://arxiv.org/abs/2006.11239", Arxiv, "2006.11239", ""},
		{"https://arxiv.org/pdf/2006.11239v2", Arxiv, "2006.11239", ""},
		{"arxiv:2006.11239", Arxiv, "2006.11239", ""},
		{"2006.11239", Arxiv, "2006.11239", ""},
		{"https://doi.org/10.1038/nature14539", DOI, "", "10.1038/nature14539"},
		{"10.1038/nature14539", DOI, "", "10.1038/nature14539"},
		{"https://ieeexplore.ieee.org/document/1234567", WebURL, "", ""},
		{"not a url at all", Unknown, "", ""},
	}
	for _, c := range cases {
		got, err := Classify(c.in)
		if err != nil {
			t.Errorf("Classify(%q) error: %v", c.in, err)
			continue
		}
		if got.Kind != c.kind || got.ArxivID != c.arxiv || got.DOI != c.doi {
			t.Errorf("Classify(%q) = {%v %q %q}, want {%v %q %q}",
				c.in, got.Kind, got.ArxivID, got.DOI, c.kind, c.arxiv, c.doi)
		}
	}
}

// The shell version searched any URL for a four-dot-five digit pattern, so an
// unrelated link containing "2023.12345" was sent to the arXiv API.
func TestArxivIDOnlyTrustedOnArxivHosts(t *testing.T) {
	got, err := Classify("https://example.com/proceedings/2023.12345/paper")
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind == Arxiv {
		t.Errorf("non-arXiv URL classified as arXiv: %+v", got)
	}
}

func TestDOITrailingPunctuation(t *testing.T) {
	cases := map[string]string{
		"doi: 10.1038/nature14539.":                       "10.1038/nature14539",
		"see 10.1016/j.mechmachtheory.2021.104321, which": "10.1016/j.mechmachtheory.2021.104321",
		"(10.1038/nature14539)":                           "10.1038/nature14539",
	}
	for in, want := range cases {
		if got := DOIFrom(in); got != want {
			t.Errorf("DOIFrom(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVersionStrippedFromArxivID(t *testing.T) {
	if got := ArxivIDFrom("https://arxiv.org/abs/2006.11239v3"); got != "2006.11239" {
		t.Errorf("got %q, want 2006.11239", got)
	}
}
