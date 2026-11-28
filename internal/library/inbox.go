package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Sidecar is the metadata the browser extension records beside a captured PDF.
//
// It exists because the page a paper is downloaded from carries structured
// citation markup that the PDF itself does not. Capturing it at that moment is
// what makes a six-month-old capture as easy to file as a fresh one.
type Sidecar struct {
	URL        string    `json:"url,omitempty"`
	Title      string    `json:"title,omitempty"`
	Authors    []string  `json:"authors,omitempty"`
	DOI        string    `json:"doi,omitempty"`
	ArxivID    string    `json:"arxiv_id,omitempty"`
	Abstract   string    `json:"abstract,omitempty"`
	Journal    string    `json:"journal,omitempty"`
	Date       string    `json:"date,omitempty"`
	Tags       []string  `json:"tags,omitempty"`
	Note       string    `json:"note,omitempty"`
	CapturedAt time.Time `json:"captured_at,omitempty"`
}

// Capture is one pending item in the inbox: a PDF, plus its sidecar if the
// extension wrote one. A PDF dropped in by hand is still a valid capture.
type Capture struct {
	PDFPath     string
	SidecarPath string
	Sidecar     *Sidecar
	ModTime     time.Time
}

// Title is the best label available for display, falling back to the filename.
func (c Capture) Title() string {
	if c.Sidecar != nil && strings.TrimSpace(c.Sidecar.Title) != "" {
		return c.Sidecar.Title
	}
	return strings.TrimSuffix(filepath.Base(c.PDFPath), ".pdf")
}

// Subtitle renders authors and source for the picker.
func (c Capture) Subtitle() string {
	if c.Sidecar == nil {
		return ""
	}
	parts := []string{}
	if len(c.Sidecar.Authors) > 0 {
		a := c.Sidecar.Authors[0]
		if len(c.Sidecar.Authors) > 1 {
			a += " et al."
		}
		parts = append(parts, a)
	}
	if c.Sidecar.Journal != "" {
		parts = append(parts, c.Sidecar.Journal)
	}
	if len(c.Sidecar.Tags) > 0 {
		parts = append(parts, "#"+strings.Join(c.Sidecar.Tags, " #"))
	}
	return strings.Join(parts, " · ")
}

// ScanInbox lists pending captures, newest first.
func ScanInbox() ([]Capture, error) {
	dir := Inbox()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var out []Capture
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".pdf") {
			continue
		}
		pdfPath := filepath.Join(dir, e.Name())
		c := Capture{PDFPath: pdfPath}
		if info, err := e.Info(); err == nil {
			c.ModTime = info.ModTime()
		}

		// The sidecar shares the PDF's basename, which is how the extension
		// pairs them without needing to agree on an identifier.
		side := strings.TrimSuffix(pdfPath, filepath.Ext(pdfPath)) + ".json"
		if b, err := os.ReadFile(side); err == nil {
			var s Sidecar
			if json.Unmarshal(b, &s) == nil {
				c.Sidecar = &s
				c.SidecarPath = side
			}
		}
		out = append(out, c)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ModTime.After(out[j].ModTime) })
	return out, nil
}

// Consume removes a capture from the inbox once it has been filed, so that
// filing visibly empties the inbox rather than leaving a growing backlog.
func Consume(c Capture) error {
	if c.SidecarPath != "" {
		os.Remove(c.SidecarPath)
	}
	return os.Remove(c.PDFPath)
}
