package contents

import "strings"

// document is contents.md split into the preamble and its tag sections.
//
// Sections keep their body as the exact lines that were read, so re-rendering
// a file nothing was added to returns it unchanged. Only the section a new
// entry belongs to is ever touched.
type document struct {
	preamble string
	sections []*section
	seen     map[string]bool
}

type section struct {
	heading string   // the "## robotics" line, as written
	tag     string   // that heading, normalised for matching
	body    []string // every line up to the next heading
}

// parse reads an existing contents.md. An empty string yields an empty
// document, which is how the file comes to be created.
func parse(src string) *document {
	d := &document{seen: map[string]bool{}}

	var pre []string
	var cur *section
	fenced := false

	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		// A heading inside a BibTeX block is not a heading.
		if !fenced && strings.HasPrefix(line, "## ") {
			cur = &section{heading: strings.TrimRight(line, " \t"), tag: headingTag(line)}
			d.sections = append(d.sections, cur)
			continue
		}
		if cur == nil {
			pre = append(pre, line)
		} else {
			cur.body = append(cur.body, line)
		}
	}

	d.preamble = strings.Join(pre, "\n")
	for _, m := range markersIn(src) {
		d.seen[m] = true
	}
	return d
}

// headingTag normalises a section heading so that "## Robotics", "## robotics"
// and "## #robotics" are all the same section. Without this a file edited by
// hand grows a second section for a tag it already has.
func headingTag(line string) string {
	return normalize(strings.TrimPrefix(line, "## "))
}

// markersIn finds every entry claim already present in the file.
func markersIn(src string) []string {
	const open = "<!-- fetchpaper:"
	var out []string
	for i := 0; ; {
		j := strings.Index(src[i:], open)
		if j < 0 {
			return out
		}
		j += i
		k := strings.Index(src[j:], "-->")
		if k < 0 {
			return out
		}
		out = append(out, strings.TrimSpace(src[j:j+k+3]))
		i = j + k + 3
	}
}

// has reports whether this entry is already written somewhere in the file,
// wherever the reader may since have moved it.
func (d *document) has(marker string) bool { return d.seen[marker] }

// insert appends an entry to the end of its tag's section, creating the
// section at the end of the file if this is the tag's first paper.
func (d *document) insert(tag, marker, block string) {
	s := d.section(tag)

	body := strings.Trim(strings.Join(s.body, "\n"), "\n")
	if body != "" {
		body += "\n\n"
	}
	body += marker + "\n" + strings.Trim(block, "\n")

	s.body = strings.Split(body, "\n")
	d.seen[marker] = true
}

func (d *document) section(tag string) *section {
	for _, s := range d.sections {
		if s.tag == tag {
			return s
		}
	}
	s := &section{heading: "## " + tag, tag: tag}
	d.sections = append(d.sections, s)
	return s
}

func (d *document) render() string {
	var b strings.Builder

	if pre := strings.Trim(d.preamble, "\n"); pre != "" {
		b.WriteString(pre + "\n")
	}
	for _, s := range d.sections {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(s.heading + "\n")
		if body := strings.Trim(strings.Join(s.body, "\n"), "\n"); body != "" {
			b.WriteString("\n" + body + "\n")
		}
	}
	return b.String()
}
