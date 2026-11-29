package connector

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/srindot/paper-fetch/internal/paper"
)

// Item is one entry as the extractor's translators produce it. The field names
// are Zotero's, because matching the wire is the whole point of this package;
// everything is turned into our own record by toPaper before it reaches the
// rest of the tool.
type Item struct {
	Key         string       `json:"id"`
	ItemType    string       `json:"itemType"`
	Title       string       `json:"title"`
	Creators    []Creator    `json:"creators"`
	Date        string       `json:"date"`
	DOI         string       `json:"DOI"`
	Abstract    string       `json:"abstractNote"`
	Publication string       `json:"publicationTitle"`
	Volume      string       `json:"volume"`
	Issue       string       `json:"issue"`
	Pages       string       `json:"pages"`
	Publisher   string       `json:"publisher"`
	URL         string       `json:"url"`
	Repository  string       `json:"repository"`
	ArchiveID   string       `json:"archiveID"`
	Tags        []Tag        `json:"tags"`
	Attachments []Attachment `json:"attachments"`
}

type Creator struct {
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	Name        string `json:"name"`
	CreatorType string `json:"creatorType"`
}

// Tag unmarshals from either {"tag":"x"} or a bare "x": translators emit both.
type Tag struct{ Tag string }

func (t *Tag) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if strings.HasPrefix(s, `"`) {
		t.Tag = strings.Trim(s, `"`)
		return nil
	}
	var obj struct {
		Tag string `json:"tag"`
	}
	if err := json.Unmarshal(b, &obj); err != nil {
		return err
	}
	t.Tag = obj.Tag
	return nil
}

type Attachment struct {
	Title    string `json:"title"`
	MIMEType string `json:"mimeType"`
	URL      string `json:"url"`
}

// zoteroToCSL maps the extractor's item types onto the CSL types the rest of
// the tool already speaks. The original is kept verbatim on the record as
// well: Zotero's vocabulary is richer than ours and discarding it would lose
// information we cannot recover.
var zoteroToCSL = map[string]string{
	"journalArticle":  paper.TypeArticle,
	"preprint":        paper.TypePreprint,
	"conferencePaper": paper.TypeConference,
	"thesis":          paper.TypeThesis,
	"report":          paper.TypeReport,
	"bookSection":     paper.TypeChapter,
	"book":            paper.TypeChapter,
	"manuscript":      paper.TypeUnknown,
	"webpage":         paper.TypeUnknown,
	"document":        paper.TypeUnknown,
	"standard":        paper.TypeReport,
	"dataset":         paper.TypeUnknown,
}

var yearRe = regexp.MustCompile(`\b(1[5-9]\d{2}|20\d{2}|21\d{2})\b`)

// arxivRe finds an arXiv id however it is written: arXiv:2408.07712,
// arxiv.org/abs/2408.07712, or arXiv's own DOI, 10.48550/arXiv.2408.07712.
var arxivRe = regexp.MustCompile(`(?i)arxiv[:/. ]\s*(\d{4}\.\d{4,5})`)

// toPaper converts an extractor item into our record.
func toPaper(it Item) *paper.Paper {
	p := &paper.Paper{
		Type:      cslType(it.ItemType),
		ItemType:  it.ItemType,
		Title:     strings.TrimSpace(it.Title),
		Abstract:  strings.TrimSpace(it.Abstract),
		DOI:       normaliseDOI(it.DOI),
		URL:       it.URL,
		Journal:   it.Publication,
		Volume:    it.Volume,
		Issue:     it.Issue,
		Pages:     it.Pages,
		Publisher: it.Publisher,
		Year:      yearOf(it.Date),
	}

	for _, c := range it.Creators {
		if c.CreatorType != "" && c.CreatorType != "author" {
			continue
		}
		p.Authors = append(p.Authors, toAuthor(c))
	}

	// arXiv preprints carry the id in archiveID or repository rather than in a
	// field of their own.
	for _, s := range []string{it.ArchiveID, it.Repository, it.URL, it.DOI} {
		if m := arxivRe.FindStringSubmatch(s); m != nil {
			p.ArxivID = m[1]
			break
		}
	}

	// Tags on a translated item are the page's own keywords — IEEE's index
	// terms, arXiv's subject classes. They describe how the publisher filed
	// the paper, not why you saved it, so they are kept as keywords and your
	// tags start empty.
	for _, t := range it.Tags {
		if v := strings.TrimSpace(t.Tag); v != "" {
			p.Keywords = append(p.Keywords, v)
		}
	}

	p.ID = identify(p)
	return p
}

func cslType(zotero string) string {
	if t, ok := zoteroToCSL[zotero]; ok {
		return t
	}
	return paper.TypeUnknown
}

func toAuthor(c Creator) paper.Author {
	if c.Name != "" && c.FirstName == "" && c.LastName == "" {
		return paper.ParseName(c.Name)
	}
	return paper.Author{Given: strings.TrimSpace(c.FirstName), Family: strings.TrimSpace(c.LastName)}
}

func yearOf(date string) int {
	m := yearRe.FindString(date)
	if m == "" {
		return 0
	}
	n := 0
	for _, r := range m {
		n = n*10 + int(r-'0')
	}
	return n
}

func normaliseDOI(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "https://doi.org/")
	s = strings.TrimPrefix(s, "http://dx.doi.org/")
	s = strings.TrimPrefix(s, "doi:")
	return strings.TrimSpace(s)
}

// identify picks the stable id for a record, preferring a real identifier so
// that the same paper captured twice is recognisable as the same paper.
func identify(p *paper.Paper) string {
	switch {
	case p.DOI != "":
		return "doi:" + strings.ToLower(p.DOI)
	case p.ArxivID != "":
		return "arxiv:" + p.ArxivID
	}
	return ""
}
