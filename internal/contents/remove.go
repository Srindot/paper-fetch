package contents

import (
	"os"
	"path/filepath"
	"strings"
)

// Remove takes a paper's entries out of contents.md, when the paper itself
// leaves the project.
//
// It removes exactly what the tool wrote and nothing else: an entry starts at
// its marker comment and ends at its closing </details>, or at the next
// marker or heading when it was written without BibTeX. Prose you added
// between entries is left where it is. A section left with nothing in it at
// all is dropped, since the tool created it; one holding your own writing is
// kept.
func Remove(dir, dirName string) (int, error) {
	path := filepath.Join(dir, File)
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	doc := parse(string(raw))
	prefix := "<!-- fetchpaper:" + dirName + "@"
	removed := 0

	kept := doc.sections[:0]
	for _, s := range doc.sections {
		var out []string
		for i := 0; i < len(s.body); i++ {
			if !strings.HasPrefix(strings.TrimSpace(s.body[i]), prefix) {
				out = append(out, s.body[i])
				continue
			}
			removed++
			i = entryEnd(s.body, i)
		}
		s.body = out
		if strings.TrimSpace(strings.Join(out, "")) != "" {
			kept = append(kept, s)
		}
	}
	doc.sections = kept

	if removed == 0 {
		return 0, nil
	}
	return removed, os.WriteFile(path, []byte(doc.render()), 0o644)
}

// entryEnd returns the index of the last line belonging to the entry whose
// marker is at start.
func entryEnd(body []string, start int) int {
	fenced := false
	for j := start + 1; j < len(body); j++ {
		t := strings.TrimSpace(body[j])
		if strings.HasPrefix(t, "```") {
			fenced = !fenced
		}
		if fenced {
			continue
		}
		if t == "</details>" {
			return j
		}
		// A one-line cross-reference ends with its own line.
		if strings.HasPrefix(t, "- [") && j == nextContent(body, start) {
			return j
		}
		if strings.HasPrefix(t, "<!-- fetchpaper:") || (strings.HasPrefix(t, "### ") && j != nextContent(body, start)) {
			return trimTrailingBlank(body, j-1)
		}
	}
	return len(body) - 1
}

func nextContent(body []string, from int) int {
	for j := from + 1; j < len(body); j++ {
		if strings.TrimSpace(body[j]) != "" {
			return j
		}
	}
	return len(body)
}

func trimTrailingBlank(body []string, j int) int {
	for j > 0 && strings.TrimSpace(body[j]) == "" {
		j--
	}
	return j
}
