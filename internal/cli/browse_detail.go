package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/paper"
)

// ── fields ──────────────────────────────────────────────────────────────────
//
// `l` on a paper moves the cursor into the preview, which becomes a list of
// fields. Each one knows what `y` copies and what `⏎` opens, so copying just
// the abstract, or opening just the DOI, is one keystroke rather than a hunt
// with the mouse.

type field struct {
	key, label, icon string
	h                hue
	value            string // what y copies
	verbatim         bool   // keep line breaks (BibTeX, notes) instead of rewrapping
	link             string // a URL or file the value points at: clickable, and what ⏎ opens
	open             func() error
	openWhat         string // shown beside the selected field: "⏎ open in browser"
}

func doiURL(doi string) string  { return "https://doi.org/" + doi }
func arxivURL(id string) string { return "https://arxiv.org/abs/" + id }
func fileURL(p string) string   { return "file://" + p }

// fields lists everything known about a paper, in reading order. Empty fields
// are left out rather than shown as blanks.
func (b *browser) fields(it *item) []field {
	g := b.g()
	p, _ := b.paperFor(it)
	if p == nil {
		p = &paper.Paper{Title: it.e.Title}
	}
	dir := it.e.LibraryPath
	pdf := filepath.Join(dir, paper.PDFFile)
	var fs []field
	add := func(f field) {
		if strings.TrimSpace(f.value) != "" {
			fs = append(fs, f)
		}
	}

	add(field{key: "title", label: "title", icon: g.journal, h: text, value: p.Title,
		link: fileURL(pdf), open: func() error { return openPDF(pdf) }, openWhat: "open the PDF"})

	var names []string
	for _, a := range p.Authors {
		names = append(names, a.Display())
	}
	add(field{key: "authors", label: plural(len(names), "author"), icon: g.users, h: iris,
		value: strings.Join(names, ", ")})

	var when []string
	if p.Year > 0 {
		when = append(when, fmt.Sprint(p.Year))
	}
	if p.ItemType != "" {
		when = append(when, p.ItemType)
	}
	add(field{key: "year", label: "published", icon: g.year, h: gold, value: strings.Join(when, " · ")})

	var venue []string
	for _, v := range []string{p.Journal, p.Publisher} {
		if v != "" {
			venue = append(venue, v)
		}
	}
	if p.Volume != "" {
		v := "vol. " + p.Volume
		if p.Issue != "" {
			v += "(" + p.Issue + ")"
		}
		venue = append(venue, v)
	}
	if p.Pages != "" {
		venue = append(venue, "pp. "+p.Pages)
	}
	add(field{key: "venue", label: "venue", icon: g.journal, h: pine, value: strings.Join(venue, " · ")})

	if p.DOI != "" {
		u := doiURL(p.DOI)
		add(field{key: "doi", label: "doi", icon: g.link, h: foam, value: p.DOI, link: u,
			open: func() error { return openExternal(u) }, openWhat: "open in browser"})
	}
	if p.ArxivID != "" {
		u := arxivURL(p.ArxivID)
		add(field{key: "arxiv", label: "arXiv", icon: g.link, h: foam, value: p.ArxivID, link: u,
			open: func() error { return openExternal(u) }, openWhat: "open in browser"})
	}
	if p.URL != "" && !strings.Contains(p.URL, p.DOI+"\x00") {
		u := p.URL
		add(field{key: "url", label: "source", icon: g.url, h: foam, value: u, link: u,
			open: func() error { return openExternal(u) }, openWhat: "open in browser"})
	}

	add(field{key: "citekey", label: "cite key", icon: g.cite, h: rose, value: p.CiteKey()})

	if len(p.Tags) > 0 {
		add(field{key: "tags", label: "tags", icon: g.tag, h: iris, value: strings.Join(p.Tags, ", ")})
	}
	if len(p.Keywords) > 0 {
		add(field{key: "keywords", label: "keywords", icon: g.journal, h: muted, value: strings.Join(p.Keywords, ", ")})
	}

	state := ""
	if p.Status != "" {
		state = statusGlyph(p.Status) + " " + p.Status
	}
	if p.Rating > 0 {
		if state != "" {
			state += "   "
		}
		state += stars(p.Rating)
	}
	add(field{key: "status", label: "reading", icon: g.check, h: gold, value: state})

	add(field{key: "abstract", label: "abstract", icon: g.page, h: subtle, value: p.Abstract})

	if notesFile := b.notesPath(it); notesFile != "" {
		raw, _ := os.ReadFile(notesFile)
		body := strings.TrimSpace(stripHeading(string(raw)))
		nf := notesFile
		if body == "" {
			body = "(empty — ⏎ to start writing)"
		}
		add(field{key: "notes", label: "your notes", icon: g.notes, h: text, value: body, verbatim: true,
			link: fileURL(nf), open: func() error { return b.editFile(nf) }, openWhat: "edit"})
	}

	if raw, err := os.ReadFile(filepath.Join(dir, paper.BibFile)); err == nil {
		add(field{key: "bibtex", label: "BibTeX", icon: g.cite, h: rose,
			value: prettyBib(string(raw)), verbatim: true})
	} else if entry, _ := bib.For(p); entry != "" {
		add(field{key: "bibtex", label: "BibTeX", icon: g.cite, h: rose,
			value: prettyBib(entry), verbatim: true})
	}

	add(field{key: "pdf", label: "PDF", icon: g.pdf, h: love, value: pdf, link: fileURL(pdf),
		open: func() error { return openPDF(pdf) }, openWhat: "open in Okular"})
	if ft := filepath.Join(dir, paper.FulltextFile); isFile(ft) {
		add(field{key: "fulltext", label: "full text", icon: g.page, h: muted, value: ft, link: fileURL(ft),
			open: func() error { return b.editFile(ft) }, openWhat: "read in $EDITOR"})
	}

	if len(it.e.UsedIn) > 0 {
		var where []string
		for _, u := range it.e.UsedIn {
			where = append(where, tildeHome(u))
		}
		sort.Strings(where)
		add(field{key: "filed", label: "filed in", icon: g.folder, h: gold, value: strings.Join(where, "\n"),
			verbatim: true})
	}
	if !it.e.AddedAt.IsZero() {
		add(field{key: "added", label: "added", icon: g.added, h: muted,
			value: it.e.AddedAt.Local().Format("Monday 2 January 2006, 15:04")})
	}
	return fs
}

func stripHeading(s string) string {
	lines := strings.SplitN(s, "\n", 2)
	if len(lines) > 0 && strings.HasPrefix(strings.TrimSpace(lines[0]), "# ") {
		if len(lines) == 2 {
			return lines[1]
		}
		return ""
	}
	return s
}

// notesPath picks the notes.md that belongs where you are: the project you
// are browsing, else the one you launched from, else any project.
func (b *browser) notesPath(it *item) string {
	pick := ""
	for _, u := range it.e.UsedIn {
		d := projectOf(u)
		if d == b.scope || (pick == "" && d == b.cwd) {
			pick = u
		}
	}
	if pick == "" && len(it.e.UsedIn) > 0 {
		pick = it.e.UsedIn[0]
	}
	if pick == "" {
		// Attached nowhere yet: a note typed in the browser at save time
		// lives with the library copy until there is a project to hold it.
		if f := filepath.Join(it.e.LibraryPath, paper.NotesFile); isFile(f) {
			return f
		}
		return ""
	}
	return filepath.Join(pick, paper.NotesFile)
}

func statusGlyph(s string) string {
	switch s {
	case "to-read":
		return "○"
	case "reading":
		return "◐"
	case "read":
		return "●"
	}
	return " "
}

func statusHue(s string) hue {
	switch s {
	case "to-read":
		return iris
	case "reading":
		return gold
	case "read":
		return foam
	}
	return love
}

func stars(n int) string {
	if n <= 0 {
		return ""
	}
	if n > 5 {
		n = 5
	}
	return strings.Repeat("★", n) + strings.Repeat("☆", 5-n)
}

// ── the field view ──────────────────────────────────────────────────────────

type detailLine struct {
	field int
	draw  func(c *canvas, x, y, lim int)
}

func (b *browser) drawDetail(c *canvas, r rect, it *item) {
	fs := b.fields(it)
	if len(fs) == 0 {
		return
	}
	if b.fieldCur >= len(fs) {
		b.fieldCur = len(fs) - 1
	}
	lim := r.x + r.w

	// Lay out every field as lines first, then scroll so the selected one is
	// in view.
	var lines []detailLine
	start := make([]int, len(fs))
	for i, f := range fs {
		f, i := f, i
		start[i] = len(lines)
		sel := i == b.fieldCur
		lines = append(lines, detailLine{i, func(c *canvas, x, y, lim int) {
			labelSt := fgb(muted)
			if sel {
				labelSt = fgb(rose)
			}
			nx := c.put(x+2, y, f.icon+"  ", fgs(f.h), lim)
			nx = c.put(nx, y, strings.ToUpper(f.label), labelSt, lim)
			if sel {
				hint := "y copy"
				if f.open != nil {
					hint += " · ⏎ " + f.openWhat
				}
				if hx := lim - textWidth(hint); hx > nx+1 { // never over the label
					c.put(hx, y, hint, fgs(muted), lim)
				}
			}
		}})

		var body []string
		if f.verbatim {
			// Keep the line breaks, but wrap long lines rather than cut them.
			for _, l := range strings.Split(f.value, "\n") {
				indent := len(l) - len(strings.TrimLeft(l, " \t"))
				w := wrapLines(l, r.w-5-indent, 400)
				if len(w) == 0 {
					body = append(body, "")
				}
				for j, wl := range w {
					if j == 0 {
						body = append(body, strings.Repeat(" ", indent)+wl)
					} else {
						body = append(body, strings.Repeat(" ", indent+2)+wl)
					}
				}
			}
		} else {
			body = wrapLines(f.value, r.w-5, 400)
		}
		valueSt := fgs(subtle)
		if sel {
			valueSt = fgs(text)
		}
		if f.link != "" && f.key != "title" && f.key != "notes" {
			valueSt = fgs(foam).linked(f.link)
			valueSt.under = sel
		}
		if f.key == "title" {
			valueSt = fgb(text).linked(f.link)
		}
		if f.key == "status" {
			valueSt = fgs(gold)
		}
		for _, l := range body {
			l := l
			lines = append(lines, detailLine{i, func(c *canvas, x, y, lim int) {
				c.put(x+5, y, l, valueSt, lim)
			}})
		}
		lines = append(lines, detailLine{-1, nil})
	}

	// Scroll: keep the selected field's heading, and as much of it as fits.
	top := start[b.fieldCur]
	end := len(lines)
	if b.fieldCur+1 < len(fs) {
		end = start[b.fieldCur+1]
	}
	if top < b.detailOff {
		b.detailOff = top
	}
	if end > b.detailOff+r.h {
		b.detailOff = end - r.h
		if b.detailOff > top {
			b.detailOff = top
		}
	}
	if b.detailOff < 0 {
		b.detailOff = 0
	}

	for i := 0; i < r.h && b.detailOff+i < len(lines); i++ {
		ln := lines[b.detailOff+i]
		y := r.y + i
		if ln.field == b.fieldCur {
			c.put(r.x, y, "▌", fgs(rose), lim)
		}
		if ln.draw != nil {
			ln.draw(c, r.x, y, lim)
		}
		if ln.field >= 0 {
			b.hits = append(b.hits, hit{r.x, lim, y, "field", ln.field})
		}
	}

	// A scroll position, when there is more than fits.
	if len(lines) > r.h {
		pct := fmt.Sprintf(" %d/%d ", b.fieldCur+1, len(fs))
		c.put(lim-textWidth(pct), r.y+r.h-1, pct, fgs(muted), lim)
	}
}

// ── menus ───────────────────────────────────────────────────────────────────

type menuItem struct {
	key     byte
	label   string
	preview string
	act     func() error
}

// targets is what a menu acts on: the marked papers, or the one under the
// cursor.
func (b *browser) targets() []*item {
	if len(b.marks) > 0 {
		var out []*item
		for _, idx := range b.shown {
			if b.marks[b.all[idx].e.LibraryPath] {
				out = append(out, b.all[idx])
			}
		}
		for _, it := range b.all {
			if b.marks[it.e.LibraryPath] && !containsItem(out, it) {
				out = append(out, it)
			}
		}
		return out
	}
	if it := b.current(); it != nil {
		return []*item{it}
	}
	return nil
}

func containsItem(xs []*item, it *item) bool {
	for _, x := range xs {
		if x == it {
			return true
		}
	}
	return false
}

func (b *browser) yankItems() []menuItem {
	its := b.targets()
	if len(its) == 0 {
		return nil
	}
	collect := func(f func(*paper.Paper, *item) string, sep string) string {
		var out []string
		for _, it := range its {
			p, _ := b.paperFor(it)
			if p == nil {
				continue
			}
			if v := f(p, it); v != "" {
				out = append(out, v)
			}
		}
		return strings.Join(out, sep)
	}
	keys := collect(func(p *paper.Paper, _ *item) string { return p.CiteKey() }, ",")
	copyAs := func(label, v string) func() error {
		return func() error {
			if v == "" {
				return fmt.Errorf("nothing to copy: no %s recorded", label)
			}
			tool, err := toClipboard(v)
			if err != nil {
				return err
			}
			what := label
			if len(its) > 1 {
				what = fmt.Sprintf("%s for %d papers", label, len(its))
			}
			b.say(what + " copied · " + tool)
			return nil
		}
	}

	bibtex := collect(func(p *paper.Paper, it *item) string {
		if raw, err := os.ReadFile(filepath.Join(it.e.LibraryPath, paper.BibFile)); err == nil {
			return prettyBib(string(raw))
		}
		e, _ := bib.For(p)
		return prettyBib(e)
	}, "\n\n")
	ref := collect(func(p *paper.Paper, _ *item) string { return reference(p) }, "\n")
	md := collect(func(p *paper.Paper, it *item) string { return markdownLink(p, it) }, "\n")
	titles := collect(func(p *paper.Paper, _ *item) string { return p.Title }, "\n")
	authors := collect(func(p *paper.Paper, _ *item) string { return p.AuthorLine() }, "\n")
	abstracts := collect(func(p *paper.Paper, _ *item) string { return p.Abstract }, "\n\n")
	dois := collect(func(p *paper.Paper, _ *item) string {
		if p.DOI != "" {
			return doiURL(p.DOI)
		}
		if p.ArxivID != "" {
			return arxivURL(p.ArxivID)
		}
		return p.URL
	}, "\n")
	pdfs := collect(func(_ *paper.Paper, it *item) string {
		return filepath.Join(it.e.LibraryPath, paper.PDFFile)
	}, "\n")

	return []menuItem{
		{'y', "cite key", keys, copyAs("cite key", keys)},
		{'c', "\\cite{…}", `\cite{` + keys + `}`, copyAs(`\cite`, `\cite{`+keys+`}`)},
		{'b', "BibTeX", firstLine(bibtex), copyAs("BibTeX", bibtex)},
		{'r', "reference", firstLine(ref), copyAs("reference", ref)},
		{'t', "title", firstLine(titles), copyAs("title", titles)},
		{'a', "authors", firstLine(authors), copyAs("authors", authors)},
		{'s', "abstract", firstLine(abstracts), copyAs("abstract", abstracts)},
		{'d', "DOI or link", firstLine(dois), copyAs("link", dois)},
		{'m', "Markdown link", firstLine(md), copyAs("Markdown link", md)},
		{'p', "PDF path", firstLine(pdfs), copyAs("PDF path", pdfs)},
		{'f', "PDF file", "paste it into mail, chat, a file manager", func() error {
			tool, err := fileToClipboard(strings.Split(pdfs, "\n"))
			if err != nil {
				return err
			}
			b.say(plural(len(its), "PDF") + " copied as files · " + tool)
			return nil
		}},
	}
}

func (b *browser) openItems() []menuItem {
	it := b.current()
	if it == nil {
		return nil
	}
	p, _ := b.paperFor(it)
	dir := it.e.LibraryPath
	items := []menuItem{
		{'o', "PDF in your reader", "Okular, as a tab", func() error {
			return openPDF(filepath.Join(dir, paper.PDFFile))
		}},
	}
	if p != nil {
		link := ""
		switch {
		case p.DOI != "":
			link = doiURL(p.DOI)
		case p.ArxivID != "":
			link = arxivURL(p.ArxivID)
		default:
			link = p.URL
		}
		if link != "" {
			items = append(items, menuItem{'l', "the paper's page", link, func() error { return openExternal(link) }})
		}
	}
	if n := b.notesPath(it); n != "" {
		items = append(items, menuItem{'n', "your notes", tildeHome(n), func() error { return b.editFile(n) }})
	}
	if ft := filepath.Join(dir, paper.FulltextFile); isFile(ft) {
		items = append(items, menuItem{'t', "full text", "fulltext.md in $EDITOR", func() error { return b.editFile(ft) }})
	}
	items = append(items,
		menuItem{'e', "the record", "info.yaml in $EDITOR", func() error {
			err := b.editFile(filepath.Join(dir, paper.InfoFile))
			refreshIndex()
			b.reload()
			return err
		}},
		menuItem{'f', "its folder", tildeHome(dir), func() error { return openExternal(dir) }},
	)
	return items
}

func (b *browser) menuItems() []menuItem {
	switch b.menu {
	case "yank":
		return b.yankItems()
	case "open":
		return b.openItems()
	}
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

// reference formats an author–year reference, the form you paste into prose.
func reference(p *paper.Paper) string {
	var sb strings.Builder
	sb.WriteString(p.AuthorLine())
	if p.Year > 0 {
		fmt.Fprintf(&sb, " (%d)", p.Year)
	}
	sb.WriteString(". " + strings.TrimSuffix(p.Title, "."))
	if p.Journal != "" {
		sb.WriteString(". " + p.Journal)
		if p.Volume != "" {
			sb.WriteString(", " + p.Volume)
			if p.Issue != "" {
				sb.WriteString("(" + p.Issue + ")")
			}
		}
		if p.Pages != "" {
			sb.WriteString(", " + p.Pages)
		}
	}
	sb.WriteString(".")
	switch {
	case p.DOI != "":
		sb.WriteString(" " + doiURL(p.DOI))
	case p.ArxivID != "":
		sb.WriteString(" " + arxivURL(p.ArxivID))
	}
	return sb.String()
}

func markdownLink(p *paper.Paper, it *item) string {
	target := fileURL(filepath.Join(it.e.LibraryPath, paper.PDFFile))
	switch {
	case p.DOI != "":
		target = doiURL(p.DOI)
	case p.ArxivID != "":
		target = arxivURL(p.ArxivID)
	}
	return "[" + p.Title + "](" + target + ")"
}

// drawMenu is a small floating panel listing one-key choices, each with a
// preview of exactly what it would copy or open.
func (b *browser) drawMenu(c *canvas) {
	items := b.menuItems()
	if len(items) == 0 {
		b.menu = ""
		return
	}
	title := " copy "
	if b.menu == "open" {
		title = " open "
	}
	if n := len(b.targets()); b.menu == "yank" && n > 1 {
		title = fmt.Sprintf(" copy · %d papers ", n)
	}
	w := 72
	if w > c.w-4 {
		w = c.w - 4
	}
	h := len(items) + 4
	x0, y0 := (c.w-w)/2, (c.h-h)/2
	b.panel(c, x0, y0, w, h, title)
	bg := surfaceC
	for i, m := range items {
		y := y0 + 2 + i
		c.put(x0+3, y, string(m.key), style{fg: gold, bg: bg, hasFg: true, hasBg: true, bold: true}, x0+w-1)
		c.put(x0+6, y, m.label, style{fg: text, bg: bg, hasFg: true, hasBg: true}, x0+w-1)
		c.put(x0+23, y, clipText(m.preview, w-26), style{fg: muted, bg: bg, hasFg: true, hasBg: true}, x0+w-1)
	}
}

// panel draws a rounded, filled box: the look shared by the help, the menus
// and confirmations.
func (b *browser) panel(c *canvas, x0, y0, w, h int, title string) {
	fill := style{fg: text, bg: surfaceC, hasFg: true, hasBg: true}
	edge := style{fg: rose, bg: surfaceC, hasFg: true, hasBg: true}
	for y := 0; y < h; y++ {
		c.fill(x0, y0+y, w, fill)
	}
	c.put(x0, y0, "╭"+strings.Repeat("─", w-2)+"╮", edge, x0+w)
	for y := 1; y < h-1; y++ {
		c.put(x0, y0+y, "│", edge, x0+w)
		c.put(x0+w-1, y0+y, "│", edge, x0+w)
	}
	c.put(x0, y0+h-1, "╰"+strings.Repeat("─", w-2)+"╯", edge, x0+w)
	ts := edge
	ts.bold = true
	c.put(x0+(w-textWidth(title))/2, y0, title, ts, x0+w)
}

// prettyBib lays a BibTeX entry out one field per line. doi.org serves entries
// on a single line, which is unreadable in a preview and awkward pasted into a
// .bib file; entries already laid out are left alone.
func prettyBib(s string) string {
	s = strings.TrimSpace(s)
	if strings.Count(s, "\n") >= 2 || !strings.HasPrefix(s, "@") {
		return s
	}
	var out strings.Builder
	depth := 0
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' && depth <= 1:
			inQuote = !inQuote
		case c == '{' && !inQuote:
			depth++
		case c == '}' && !inQuote:
			depth--
			if depth == 0 {
				out.WriteString("\n}")
				continue
			}
		}
		out.WriteByte(c)
		if c == ',' && depth == 1 && !inQuote {
			out.WriteString("\n ")
			for i+1 < len(s) && s[i+1] == ' ' {
				i++
			}
			out.WriteByte(' ')
		}
	}
	return out.String()
}
