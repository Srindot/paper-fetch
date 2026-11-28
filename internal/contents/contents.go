// Package contents maintains contents.md: a human-readable table of contents
// for the papers filed in one directory, grouped by tag.
//
// The file is appended to, never regenerated. Everything already written in it
// — including prose you add yourself — is left byte for byte alone, and only
// papers it does not yet mention are inserted. That is the same promise
// info.yaml makes, for the same reason: a file the tool rewrites is a file you
// cannot safely edit.
package contents

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/srindot/paper-fetch/internal/paper"
)

// File is the name of the table of contents, in the directory papers are
// filed into.
const File = "contents.md"

// Untagged is the section papers with no tags of their own are listed under.
const Untagged = "untagged"

const header = `# Contents

Papers filed in this directory, grouped by tag.

This file is maintained by fetchpaper, which only ever *appends* to it: new
papers are inserted under their tag and nothing already here is rewritten, so
anything you add yourself is safe. Each entry is claimed by the HTML comment
above it — delete that comment to have the entry written again.
`

// Update adds an entry for every paper in dir that contents.md does not
// already list, creating the file if it is missing. It reports how many
// entries it added.
//
// A paper appears in full under its first tag and as a one-line reference
// under the others, so that a paper carrying four tags does not put four
// copies of its abstract in the file.
func Update(dir string) (int, error) {
	papers, err := scan(dir)
	if err != nil {
		return 0, err
	}
	if len(papers) == 0 {
		return 0, nil
	}

	path := filepath.Join(dir, File)
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return 0, err
	}

	doc := parse(string(old))
	if doc.preamble == "" {
		doc.preamble = header
	}

	added := 0
	for _, e := range papers {
		for i, tag := range e.tags() {
			m := marker(e.dirName, tag)
			if doc.has(m) {
				continue
			}
			if i == 0 {
				doc.insert(tag, m, full(e))
			} else {
				doc.insert(tag, m, reference(e))
			}
			added++
		}
	}
	if added == 0 {
		return 0, nil
	}
	return added, os.WriteFile(path, []byte(doc.render()), 0o644)
}

// item is one paper directory, as contents.md needs to describe it.
type item struct {
	dirName string
	dir     string
	paper   *paper.Paper
	bibtex  string
}

func (e item) tags() []string {
	if len(e.paper.Tags) == 0 {
		return []string{Untagged}
	}
	out := make([]string, 0, len(e.paper.Tags))
	for _, t := range e.paper.Tags {
		if t = normalize(t); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return []string{Untagged}
	}
	// Your own tags come first, so the full entry lands under a tag you chose
	// rather than under a namespaced one the resolver happened to attach
	// ("arxiv:cs.lg" would otherwise win on alphabetical order alone).
	sort.SliceStable(out, func(i, j int) bool {
		di, dj := strings.Contains(out[i], ":"), strings.Contains(out[j], ":")
		if di != dj {
			return dj
		}
		return out[i] < out[j]
	})
	return out
}

// scan collects the paper directories sitting directly inside dir.
func scan(dir string) ([]item, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []item
	for _, de := range entries {
		if !de.IsDir() {
			continue
		}
		sub := filepath.Join(dir, de.Name())
		p, err := paper.LoadInfo(sub)
		if err != nil {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(sub, paper.BibFile))
		out = append(out, item{dirName: de.Name(), dir: sub, paper: p, bibtex: strings.TrimSpace(string(b))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].dirName < out[j].dirName })
	return out, nil
}

// marker claims one (paper, tag) pair. It is an HTML comment so that it is
// invisible once rendered but obvious in the raw file.
func marker(dirName, tag string) string {
	return fmt.Sprintf("<!-- fetchpaper:%s@%s -->", dirName, tag)
}

// full renders the complete entry: title, authors, abstract, BibTeX.
func full(e item) string {
	p := e.paper
	var b strings.Builder

	fmt.Fprintf(&b, "### %s\n\n", strings.TrimSpace(p.Title))

	if line := authors(p); line != "" {
		fmt.Fprintf(&b, "**%s**\n\n", line)
	}

	if meta := metaLine(e); meta != "" {
		fmt.Fprintf(&b, "%s\n\n", meta)
	}

	if abs := paragraphs(p.Abstract); abs != "" {
		fmt.Fprintf(&b, "%s\n\n", abs)
	} else {
		b.WriteString("*No abstract recorded.*\n\n")
	}

	if e.bibtex != "" {
		b.WriteString("<details><summary>BibTeX</summary>\n\n")
		fmt.Fprintf(&b, "```bibtex\n%s\n```\n\n", e.bibtex)
		b.WriteString("</details>\n")
	}
	return b.String()
}

// reference is the one-line form used under a paper's second and later tags.
func reference(e item) string {
	p := e.paper
	line := fmt.Sprintf("- [%s](#%s)", strings.TrimSpace(p.Title), anchor(p.Title))
	if a := p.AuthorLine(); a != "" && a != "Unknown author" {
		line += " — " + a
	}
	if p.Year > 0 {
		line += fmt.Sprintf(", %d", p.Year)
	}
	return line + "\n"
}

// authors lists every author, because a table of contents is reference
// material: "et al." is right for a terminal, wrong for a bibliography.
func authors(p *paper.Paper) string {
	names := make([]string, 0, len(p.Authors))
	for _, a := range p.Authors {
		if d := strings.TrimSpace(a.Display()); d != "" {
			names = append(names, d)
		}
	}
	return strings.Join(names, ", ")
}

// metaLine carries the year, venue, identifier and the local links, so the
// entry is navigable without leaving the file.
func metaLine(e item) string {
	p := e.paper
	var parts []string
	if p.Year > 0 {
		parts = append(parts, fmt.Sprint(p.Year))
	}
	if p.Journal != "" {
		parts = append(parts, "*"+p.Journal+"*")
	}
	switch {
	case p.DOI != "":
		parts = append(parts, fmt.Sprintf("[doi:%s](https://doi.org/%s)", p.DOI, p.DOI))
	case p.ArxivID != "":
		parts = append(parts, fmt.Sprintf("[arXiv:%s](https://arxiv.org/abs/%s)", p.ArxivID, p.ArxivID))
	case p.URL != "":
		parts = append(parts, fmt.Sprintf("[source](%s)", p.URL))
	}
	for _, f := range []struct{ label, name string }{
		{"PDF", paper.PDFFile},
		{"notes", paper.NotesFile},
	} {
		// A paywalled paper is filed without a document; a dead link in the
		// contents would be worse than no link.
		if _, err := os.Stat(filepath.Join(e.dir, f.name)); err == nil {
			parts = append(parts, fmt.Sprintf("[%s](%s)", f.label, link(e.dirName, f.name)))
		}
	}
	if len(p.Tags) > 0 {
		parts = append(parts, "`#"+strings.Join(p.Tags, "` `#")+"`")
	}
	return strings.Join(parts, " · ")
}

// link builds a relative URL that works from contents.md, with the spaces and
// other awkward characters a directory name may legally contain escaped.
func link(parts ...string) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.ReplaceAll(strings.ReplaceAll(p, "%", "%25"), " ", "%20")
	}
	return "./" + strings.Join(out, "/")
}

// paragraphs collapses the line wrapping an extracted abstract arrives with,
// while keeping genuine paragraph breaks.
func paragraphs(s string) string {
	var out []string
	for _, para := range strings.Split(strings.TrimSpace(s), "\n\n") {
		if f := strings.Join(strings.Fields(para), " "); f != "" {
			out = append(out, f)
		}
	}
	return strings.Join(out, "\n\n")
}

var anchorDrop = regexp.MustCompile(`[^a-z0-9 -]+`)

// anchor reproduces the heading slug markdown renderers generate, so the
// cross-reference links resolve.
func anchor(title string) string {
	s := strings.ToLower(paper.Asciify(strings.TrimSpace(title)))
	s = anchorDrop.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), "-")
}

func normalize(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	t = strings.TrimPrefix(t, "#")
	return strings.Join(strings.Fields(t), "-")
}
