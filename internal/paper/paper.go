// Package paper holds the record that every other package reads and writes.
//
// The record is deliberately close to CSL-JSON, the citation interchange format
// used by reference managers, rather than to BibTeX. BibTeX is a serialisation
// format with an ambiguous data model; CSL has structured author parts and
// typed dates, which is what makes correct output possible.
package paper

import (
	"fmt"
	"strings"
	"time"
)

// Type values follow CSL item types.
const (
	TypeArticle    = "article-journal"
	TypePreprint   = "preprint"
	TypeConference = "paper-conference"
	TypeThesis     = "thesis"
	TypeReport     = "report"
	TypeChapter    = "chapter"
	TypeUnknown    = "document"
)

// Paper is the human-facing bibliographic record, stored as info.yaml.
//
// Everything the tool itself needs to track — where the text came from, how
// confident the metadata is, which projects hold a copy — lives in Provenance
// instead, in a separate file. That split exists so this file can be written
// once and then left alone: a record the tool never rewrites is a record whose
// hand edits can never be clobbered.
type Paper struct {
	ID       string   `yaml:"id"`
	Type     string   `yaml:"type"`
	ItemType string   `yaml:"item_type,omitempty"`
	Title    string   `yaml:"title"`
	Authors  []Author `yaml:"authors,omitempty"`
	Year     int      `yaml:"year,omitempty"`
	Abstract string   `yaml:"abstract,omitempty"`

	DOI     string `yaml:"doi,omitempty"`
	ArxivID string `yaml:"arxiv_id,omitempty"`
	URL     string `yaml:"url,omitempty"`

	Journal   string `yaml:"journal,omitempty"`
	Volume    string `yaml:"volume,omitempty"`
	Issue     string `yaml:"issue,omitempty"`
	Pages     string `yaml:"pages,omitempty"`
	Publisher string `yaml:"publisher,omitempty"`

	// Tags are yours: typed in the browser popup or added with t. Keywords
	// are the publisher's, as the page supplied them — searchable, shown,
	// but kept out of your tags so they do not bury the ones you chose.
	Tags     []string `yaml:"tags,omitempty"`
	Keywords []string `yaml:"keywords,omitempty"`

	// Reading state and a 1–5 rating, kept in the record itself rather than a
	// database: a hand-edited "status: read" is as good as one set by the tool.
	Status string `yaml:"status,omitempty"` // to-read, reading, read
	Rating int    `yaml:"rating,omitempty"`
}

// Reading states, in the order `r` cycles through them.
var Statuses = []string{"", "to-read", "reading", "read"}

// Confidence records how much to trust the metadata, so that low-quality
// records can be found and corrected deliberately rather than discovered in a
// bibliography at the worst possible moment.
type Confidence string

const (
	High   Confidence = "high"   // from an authority, keyed on an identifier
	Medium Confidence = "medium" // from page markup or a fuzzy title match
	Low    Confidence = "low"    // guessed from the document itself
)

// Provenance is tool-managed state. Users may read it; the tool may rewrite it.
type Provenance struct {
	SchemaVersion int        `yaml:"schema_version"`
	LibraryID     string     `yaml:"library_id,omitempty"`
	MetadataFrom  string     `yaml:"metadata_from"`
	Confidence    Confidence `yaml:"metadata_confidence"`
	FulltextFrom  string     `yaml:"fulltext_from"`
	SourceURL     string     `yaml:"source_url,omitempty"`
	ContentHash   string     `yaml:"content_hash,omitempty"`
	AddedAt       time.Time  `yaml:"added_at"`
	UsedIn        []string   `yaml:"used_in,omitempty"`
}

// FirstAuthor returns the lead author, or an empty Author when none is known.
func (p *Paper) FirstAuthor() Author {
	if len(p.Authors) == 0 {
		return Author{}
	}
	return p.Authors[0]
}

// AuthorLine renders authors for display, abbreviating long lists.
func (p *Paper) AuthorLine() string {
	switch len(p.Authors) {
	case 0:
		return "Unknown author"
	case 1:
		return p.Authors[0].Display()
	case 2:
		return p.Authors[0].Display() + " and " + p.Authors[1].Display()
	}
	if len(p.Authors) > 4 {
		return p.Authors[0].Display() + " et al."
	}
	names := make([]string, 0, len(p.Authors))
	for _, a := range p.Authors {
		names = append(names, a.Display())
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// BibAuthors renders the author list in BibTeX's own separator form.
func (p *Paper) BibAuthors() string {
	parts := make([]string, 0, len(p.Authors))
	for _, a := range p.Authors {
		if s := a.BibTeX(); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " and ")
}

// DirName is the folder a paper is stored in, in the library and in projects
// alike. Readable without the tool, which is the whole point.
func (p *Paper) DirName() string {
	author := Slug(p.FirstAuthor().Sortable(), 24)
	if author == "" {
		author = "Unknown"
	}
	year := "n_d"
	if p.Year > 0 {
		year = fmt.Sprintf("%d", p.Year)
	}
	title := Slug(p.Title, 48)
	if title == "" {
		title = "Untitled"
	}
	return fmt.Sprintf("%s_%s_%s", author, year, title)
}

// CiteKey is the BibTeX key: lead author's family name plus year, plus the
// first meaningful word of the title to keep keys distinct.
func (p *Paper) CiteKey() string {
	author := Slug(p.FirstAuthor().Sortable(), 20)
	if author == "" {
		author = "unknown"
	}
	key := strings.ToLower(author)
	if p.Year > 0 {
		key += fmt.Sprintf("%d", p.Year)
	}
	for _, w := range strings.Fields(Asciify(p.Title)) {
		w = strings.ToLower(slugDrop.ReplaceAllString(w, ""))
		if len(w) > 3 && !stopWords[w] {
			key += w
			break
		}
	}
	return key
}

var stopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true,
	"this": true, "that": true, "into": true, "using": true, "via": true,
	"towards": true, "toward": true, "about": true, "over": true, "under": true,
}

// Valid reports whether the record carries the minimum needed to file it.
func (p *Paper) Valid() error {
	if strings.TrimSpace(p.Title) == "" {
		return fmt.Errorf("paper has no title")
	}
	return nil
}
