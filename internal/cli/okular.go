package cli

import (
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/paper"
)

// Where you stopped reading. Okular already remembers it: every document it
// opens gets a small XML record in its data directory holding, among other
// things, the page you were on when you closed it, and Okular reopens there by
// itself. fetchpaper reads that record so the browser can show the bookmark
// without you setting one.
//
// The record is named <bytes>.<filename>.xml. Every stored PDF is called
// paper.pdf, so two papers of exactly the same size would share a name; the
// path recorded inside is checked against this paper's own copies before the
// position is believed.

type readingSpot struct {
	Page int       // 1-based
	When time.Time // when Okular last wrote it
}

type docdata struct {
	URL     string `xml:"url,attr"`
	General struct {
		History struct {
			Current struct {
				Viewport string `xml:"viewport,attr"`
			} `xml:"current"`
		} `xml:"history"`
	} `xml:"generalInfo"`
}

func okularDocdataDir() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(h, ".local", "share")
	}
	return filepath.Join(base, "okular", "docdata")
}

// docdataFile names the record Okular keeps for the paper in libDir.
func docdataFile(libDir string) (string, os.FileInfo) {
	fi, err := os.Stat(filepath.Join(libDir, paper.PDFFile))
	if err != nil {
		return "", nil
	}
	f := filepath.Join(okularDocdataDir(), fmt.Sprintf("%d.%s.xml", fi.Size(), paper.PDFFile))
	st, err := os.Stat(f)
	if err != nil {
		return "", nil
	}
	return f, st
}

// readSpot parses one record, accepting it only if it describes a copy of
// this paper: the library's or one of its project copies.
func readSpot(file string, copies []string) (readingSpot, bool) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return readingSpot{}, false
	}
	var d docdata
	if xml.Unmarshal(raw, &d) != nil {
		return readingSpot{}, false
	}
	at := filepath.Dir(strings.TrimPrefix(d.URL, "file://"))
	mine := false
	for _, c := range copies {
		if c != "" && filepath.Clean(c) == filepath.Clean(at) {
			mine = true
			break
		}
	}
	if !mine {
		return readingSpot{}, false
	}
	// viewport="7;C2:0.49:0.79:1" — the page index comes first, from zero.
	vp := d.General.History.Current.Viewport
	idx, err := strconv.Atoi(strings.SplitN(vp, ";", 2)[0])
	if err != nil || idx < 0 {
		return readingSpot{}, false
	}
	fi, _ := os.Stat(file)
	var when time.Time
	if fi != nil {
		when = fi.ModTime()
	}
	return readingSpot{Page: idx + 1, When: when}, true
}

type spotCache struct {
	mod  time.Time
	spot readingSpot
	ok   bool
}

// spot returns where you stopped in a paper, reading Okular's record only
// when it has changed since last time.
func (b *browser) spot(it *item) (readingSpot, bool) {
	file, st := docdataFile(it.e.LibraryPath)
	if st == nil {
		return readingSpot{}, false
	}
	if v, ok := b.spots.Load(it.e.LibraryPath); ok {
		if c := v.(spotCache); c.mod.Equal(st.ModTime()) {
			return c.spot, c.ok
		}
	}
	copies := append([]string{it.e.LibraryPath}, it.e.UsedIn...)
	s, ok := readSpot(file, copies)
	b.spots.Store(it.e.LibraryPath, spotCache{mod: st.ModTime(), spot: s, ok: ok})
	return s, ok
}

// bookmark describes the reading position in words, and how far through
// the paper it is when the page count is known.
func (b *browser) bookmark(it *item) (label string, frac float64, ok bool) {
	s, found := b.spot(it)
	if !found || s.Page <= 1 || it.e.Status == "read" {
		return "", 0, false
	}
	label = fmt.Sprintf("p. %d", s.Page)
	if v, have := b.pages.Load(it.e.LibraryPath); have {
		if n := v.(int); n > 0 {
			label = fmt.Sprintf("p. %d of %d", s.Page, n)
			frac = float64(s.Page) / float64(n)
		}
	}
	return label, frac, true
}

// progressBar splits a short bar into its done and remaining parts, drawn in
// two colours by the caller.
func progressBar(frac float64, w int) (done, left string) {
	full, empty := "━", "─"
	if !unicodeOK {
		full, empty = "=", "-"
	}
	n := int(frac*float64(w) + 0.5)
	n = max(0, min(w, n))
	return strings.Repeat(full, n), strings.Repeat(empty, w-n)
}
