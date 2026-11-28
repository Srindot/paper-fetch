// Package extract turns a PDF into text worth searching.
//
// The functions that shape text are deliberately pure: they take a string and
// return a string, with no file or network access, so they can be exercised
// against saved samples without downloading anything.
package extract

import (
	"regexp"
	"strings"
)

// Reflow rebuilds paragraphs from PDF line output.
//
// A PDF's line breaks record where the page ran out of width, not where a
// sentence ended. Preserving them freezes that accident into the text and
// breaks phrase search: "a contrastive\nloss" will not match a search for
// "contrastive loss". Joining lines within a paragraph fixes that, and
// paragraph boundaries are recovered from blank lines and from short lines that
// end in sentence punctuation.
func Reflow(s string) string {
	var paras []string
	var cur []string

	flush := func() {
		if len(cur) > 0 {
			paras = append(paras, strings.Join(cur, " "))
			cur = nil
		}
	}

	lines := strings.Split(s, "\n")
	for i, raw := range lines {
		line := strings.TrimRight(raw, " \t\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}

		trimmed := strings.TrimSpace(line)

		// A heading or list item stands alone rather than merging into the
		// paragraph above it.
		if isStandalone(trimmed) {
			flush()
			paras = append(paras, trimmed)
			continue
		}

		if strings.HasSuffix(trimmed, "-") && !strings.HasSuffix(trimmed, "--") {
			// Hyphenation at a line end: glue the halves back together so the
			// whole word is searchable.
			if next := nextNonEmpty(lines, i+1); next != "" && startsLower(next) {
				cur = append(cur, strings.TrimSuffix(trimmed, "-"))
				cur[len(cur)-1] += "\x00join"
				continue
			}
		}
		cur = append(cur, trimmed)
	}
	flush()

	out := strings.Join(paras, "\n\n")
	// Apply the hyphen joins recorded above.
	out = strings.ReplaceAll(out, "\x00join ", "")
	out = strings.ReplaceAll(out, "\x00join", "")
	return collapseBlank(out)
}

func nextNonEmpty(lines []string, from int) string {
	for i := from; i < len(lines) && i < from+3; i++ {
		if t := strings.TrimSpace(lines[i]); t != "" {
			return t
		}
	}
	return ""
}

func startsLower(s string) bool {
	r := []rune(s)
	return len(r) > 0 && r[0] >= 'a' && r[0] <= 'z'
}

var (
	bulletRe  = regexp.MustCompile(`^\s*([-*\x{2022}\x{00b7}\x{25cf}]|\(?\d+[.)])\s+`)
	headingRe = regexp.MustCompile(`^\s*(\d+(\.\d+)*\.?\s+\S|[IVXLC]+\.\s+\S|#{1,6}\s)`)
	blankRe   = regexp.MustCompile(`\n{3,}`)
)

func isStandalone(s string) bool {
	if bulletRe.MatchString(s) || headingRe.MatchString(s) {
		return true
	}
	// An all-caps short line is almost always a section heading.
	if len(s) < 60 && s == strings.ToUpper(s) && strings.ContainsAny(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		return true
	}
	return false
}

func collapseBlank(s string) string {
	return strings.TrimSpace(blankRe.ReplaceAllString(s, "\n\n"))
}

// StripRunningHeads removes the repeated furniture at the top and bottom of
// each page: journal names, running titles, page numbers.
//
// It works by splitting on form feeds, which pdftotext emits between pages, and
// dropping any short line near a page edge that recurs on most pages.
func StripRunningHeads(s string) string {
	pages := strings.Split(s, "\f")
	if len(pages) < 3 {
		return s
	}

	counts := map[string]int{}
	for _, p := range pages {
		for _, l := range edgeLines(p) {
			counts[normalizeEdge(l)]++
		}
	}

	threshold := len(pages) / 2
	if threshold < 2 {
		threshold = 2
	}

	var out []string
	for _, p := range pages {
		var kept []string
		for _, l := range strings.Split(p, "\n") {
			key := normalizeEdge(l)
			if key != "" && counts[key] >= threshold {
				continue
			}
			kept = append(kept, l)
		}
		out = append(out, strings.Join(kept, "\n"))
	}
	return strings.Join(out, "\n")
}

// edgeLines returns the handful of non-empty lines at the start and end of a
// page, which is where running heads live.
func edgeLines(page string) []string {
	var lines []string
	for _, l := range strings.Split(page, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	const edge = 2
	var out []string
	for i, l := range lines {
		if i < edge || i >= len(lines)-edge {
			out = append(out, l)
		}
	}
	return out
}

var digitsRe = regexp.MustCompile(`\d+`)

// normalizeEdge blanks out digits so that "Page 4" and "Page 5" count as the
// same running footer, and rejects lines that read like prose.
//
// The digit blanking is what makes page numbers detectable, but it would also
// make two body lines differing only in a number look identical, so anything
// sentence-shaped is excluded first.
func normalizeEdge(l string) string {
	t := strings.TrimSpace(l)
	if !plausibleFurniture(t) {
		return ""
	}
	return digitsRe.ReplaceAllString(t, "#")
}

func plausibleFurniture(t string) bool {
	switch {
	case t == "", len(t) > 70:
		return false
	case len(t) <= 25:
		return true // page numbers and short footers
	case strings.HasSuffix(t, "."):
		return false // reads like a sentence
	case len(strings.Fields(t)) > 12:
		return false
	}
	return true
}

// Clean runs the full text pipeline in the order the stages depend on.
func Clean(raw string) string {
	return Reflow(StripRunningHeads(raw))
}
