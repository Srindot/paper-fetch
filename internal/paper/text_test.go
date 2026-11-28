package paper

import "testing"

// Deleting non-ASCII bytes, as the shell version did, turned Müller into
// "Mller" and Gómez into "Gmez". Transliteration keeps the letter.
func TestAsciify(t *testing.T) {
	cases := map[string]string{
		"Müller":   "Muller",
		"Gómez":    "Gomez",
		"Łukasz":   "Lukasz",
		"Søren":    "Soren",
		"Straße":   "Strasse",
		"Çalışkan": "Caliskan",
		"Ngô Bảo":  "Ngo Bao",
		"plain":    "plain",
	}
	for in, want := range cases {
		if got := Asciify(in); got != want {
			t.Errorf("Asciify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSlug(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Attention Is All You Need", "Attention_Is_All_You_Need"},
		{"Müller & Co.: a study", "Muller_Co_a_study"},
		{"  spaced   out  ", "spaced_out"},
	}
	for _, c := range cases {
		if got := Slug(c.in, 0); got != c.want {
			t.Errorf("Slug(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSlugTruncatesOnWordBoundary(t *testing.T) {
	got := Slug("Denoising Diffusion Probabilistic Models For Images", 30)
	if len(got) > 30 {
		t.Errorf("Slug too long: %q", got)
	}
	if got[len(got)-1] == '_' {
		t.Errorf("Slug ends with separator: %q", got)
	}
}

func TestDirNameAndCiteKey(t *testing.T) {
	p := &Paper{
		Title:   "Denoising Diffusion Probabilistic Models",
		Authors: []Author{ParseName("Jonathan Ho")},
		Year:    2020,
	}
	if got, want := p.DirName(), "Ho_2020_Denoising_Diffusion_Probabilistic_Models"; got != want {
		t.Errorf("DirName() = %q, want %q", got, want)
	}
	if got, want := p.CiteKey(), "ho2020denoising"; got != want {
		t.Errorf("CiteKey() = %q, want %q", got, want)
	}
}

func TestDirNameSurvivesMissingData(t *testing.T) {
	p := &Paper{Title: "Untitled"}
	if got := p.DirName(); got != "Unknown_n_d_Untitled" {
		t.Errorf("DirName() = %q", got)
	}
}
