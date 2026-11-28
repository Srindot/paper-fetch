package resolve

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/paper"
)

// NASA's Technical Report Server.
//
// It carries the NACA and NASA back catalogue: scanned reports from the 1920s
// onward, almost none of which have a DOI and most of which OCR badly. Reading
// such a document for its metadata produces nonsense — one of these filed
// itself as "TECT I AL Mi.'iORAITDUMS", which is OCR of the words "TECHNICAL
// MEMORANDUMS" in a page header. The number in the URL resolves to the real
// record in one request, which is why this resolver exists.

type ntrsCitation struct {
	Title            string `json:"title"`
	Abstract         string `json:"abstract"`
	DistributionDate string `json:"distributionDate"`
	PublicationDate  string `json:"publicationDate"`
	Created          string `json:"created"`
	DocumentType     string `json:"stiType"`
	Publications     []struct {
		PublicationDate string `json:"publicationDate"`
		Publisher       string `json:"publisher"`
	} `json:"publications"`
	AuthorAffiliations []struct {
		Meta struct {
			Author struct {
				Name string `json:"name"`
			} `json:"author"`
		} `json:"meta"`
	} `json:"authorAffiliations"`
}

// NTRS resolves a NASA technical report number.
func NTRS(id string) (*paper.Paper, error) {
	body, err := fetch.GetBytes("https://ntrs.nasa.gov/api/citations/"+id, "application/json")
	if err != nil {
		return nil, err
	}
	var c ntrsCitation
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("ntrs: %w", err)
	}
	if strings.TrimSpace(c.Title) == "" {
		return nil, fmt.Errorf("ntrs: no record for %s", id)
	}

	p := &paper.Paper{
		ID:        "ntrs:" + id,
		Type:      paper.TypeReport,
		Title:     tidy(c.Title),
		Abstract:  tidy(c.Abstract),
		URL:       "https://ntrs.nasa.gov/citations/" + id,
		Publisher: "NASA",
	}

	// NTRS gives names as "Family, Given", which ParseName reads directly.
	for _, a := range c.AuthorAffiliations {
		if n := strings.TrimSpace(a.Meta.Author.Name); n != "" {
			p.Authors = append(p.Authors, paper.ParseName(n))
		}
	}

	// Publication date first: distributionDate is when NASA digitised the
	// scan, which for a 1923 report is a year in the 2010s.
	for _, d := range []string{publicationDate(c), c.PublicationDate, c.Created, c.DistributionDate} {
		if y := yearFrom(d); y > 0 {
			p.Year = y
			break
		}
	}
	for _, pub := range c.Publications {
		if pub.Publisher != "" {
			p.Publisher = tidy(pub.Publisher)
			break
		}
	}
	return p, nil
}

func publicationDate(c ntrsCitation) string {
	for _, pub := range c.Publications {
		if pub.PublicationDate != "" {
			return pub.PublicationDate
		}
	}
	return ""
}

// yearFrom reads the leading year of an ISO-8601 timestamp.
func yearFrom(s string) int {
	if len(s) < 4 {
		return 0
	}
	y := atoi(s[:4])
	if y < 1800 || y > 2200 {
		return 0
	}
	return y
}
