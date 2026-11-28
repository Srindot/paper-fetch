package source

import (
	"regexp"
	"strings"
)

// Site identifiers.
//
// A great many papers carry an identifier in the URL you were already looking
// at. Reading it costs one regular expression and turns a document that would
// otherwise be mined for text into one resolved from an authority.
//
// This is deliberately a small table rather than a plugin system. Each rule is
// data: a host to match and where the identifier sits in the path. A rule that
// breaks when a site is redesigned loses one source, not the tool, and the
// identifier recovered here is always handed to a real resolver — nothing in
// this file parses a page.
type SiteRef struct {
	Site string // which authority to ask
	ID   string // the identifier to ask it about
}

type siteRule struct {
	site string
	host string // matched as a suffix of the hostname
	id   *regexp.Regexp
}

// The sites worth a rule are the ones that publish an identifier and an API to
// resolve it with. Everything else is better served by the DOI in its URL.
var siteRules = []siteRule{
	// NASA's technical report server: the whole NACA and NASA back catalogue,
	// most of it scanned, none of it carrying a DOI, all of it with metadata
	// behind a public API keyed on the number in the URL.
	{"ntrs", "ntrs.nasa.gov", regexp.MustCompile(`/citations/(\d{6,})`)},
}

// SiteRefFrom reads an identifier out of a URL, if a known site publishes one
// there.
func SiteRefFrom(host, path string) *SiteRef {
	host = strings.ToLower(host)
	if i := strings.Index(host, ":"); i >= 0 {
		host = host[:i] // strip a port
	}
	for _, r := range siteRules {
		if host != r.host && !strings.HasSuffix(host, "."+r.host) {
			continue
		}
		if m := r.id.FindStringSubmatch(path); m != nil {
			return &SiteRef{Site: r.site, ID: m[1]}
		}
	}
	return nil
}
