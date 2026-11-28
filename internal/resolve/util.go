package resolve

import (
	"html"
	"regexp"
	"strings"
)

var (
	wsRe      = regexp.MustCompile(`\s+`)
	tagRe     = regexp.MustCompile(`<[^>]*>`)
	arxivIDRe = regexp.MustCompile(`\d{4}\.\d{4,5}`)
)

// tidy normalises whitespace in a field that an API returned with the line
// wrapping of its source document still in it.
func tidy(s string) string {
	return strings.TrimSpace(wsRe.ReplaceAllString(s, " "))
}

// stripJATS turns Crossref's abstract, which is JATS XML, into plain prose.
func stripJATS(s string) string {
	if s == "" {
		return ""
	}
	s = regexp.MustCompile(`(?is)<title>.*?</title>`).ReplaceAllString(s, "")
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = tidy(s)
	// Publishers often prefix the word "Abstract" inside the field itself.
	return strings.TrimSpace(strings.TrimPrefix(s, "Abstract"))
}

func truncate(s string, n int) string {
	s = tidy(s)
	if len(s) <= n {
		return s
	}
	return s[:n]
}
