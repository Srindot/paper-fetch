package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/paper"
)

// line writes one row of the alt screen. Raw mode means we supply the carriage
// return ourselves, and clearLine stops a previous longer row showing through.
func line(s string) { fmt.Print(s + clearLine + "\r\n") }

func (b *browser) draw() {
	fmt.Print(homeCursor + clearBelow)
	rule := strings.Repeat(glyph("─", "-"), b.w-4)

	// Header: what this is, and how much of it you are looking at.
	count := fmt.Sprintf("%s shown", plural(len(b.shown), "paper"))
	if len(b.shown) == len(b.all) {
		count = plural(len(b.all), "paper")
	}
	b.mu.RLock()
	loaded := b.loaded
	b.mu.RUnlock()
	if loaded < len(b.all) {
		count += dim(fmt.Sprintf("  · indexing %d/%d", loaded, len(b.all)))
	}
	line("")
	line("  " + bold("fetchpaper") + " " + dim(gDot()) + " " + accent("inbox") +
		strings.Repeat(" ", max(1, b.w-26-visibleLen(count))) + secondary(count))

	// Search line.
	if b.typing || b.query != "" {
		caret := " "
		if b.typing {
			caret = accent(gBullet())
		}
		q := b.query
		if b.typing {
			q += dim("▏")
		}
		line("  " + caret + " " + q)
	}
	line("  " + dim(rule))

	if len(b.shown) == 0 {
		line("")
		line("  " + secondary("Nothing matches."))
		b.drawFooter(rule)
		return
	}

	// Keep the cursor on screen.
	rows := b.listRows()
	if b.cursor < b.offset {
		b.offset = b.cursor
	}
	if b.cursor >= b.offset+rows {
		b.offset = b.cursor - rows + 1
	}

	for i := b.offset; i < len(b.shown) && i < b.offset+rows; i++ {
		it := b.all[b.shown[i]]
		b.drawRow(it, i == b.cursor)
	}

	b.drawDetail(rule)
	b.drawFooter(rule)
}

func (b *browser) drawRow(it *item, selected bool) {
	e := it.e
	marker := "  "
	title := truncate(e.Title, b.w-16)
	if selected {
		marker = accent(glyph("▌", "|")) + " "
		title = bold(title)
	} else {
		title = secondary(title)
	}

	right := ""
	if e.Year > 0 {
		right = year(fmt.Sprint(e.Year))
	}
	pad := max(1, b.w-6-visibleLen(truncate(e.Title, b.w-16))-visibleLen(right))
	line(marker + title + strings.Repeat(" ", pad) + right)

	sub := e.Authors
	if sub == "" {
		sub = e.FirstAuthor
	}
	if sub == "" {
		sub = "Unknown author"
	}
	second := "    " + dim(truncate(sub, 48))
	if len(e.Tags) > 0 {
		second += "  " + tagged("#"+strings.Join(e.Tags, " #"))
	}
	line(second)
}

// drawDetail is the panel under the list: everything about the highlighted
// paper that you would otherwise have to open a file to learn.
func (b *browser) drawDetail(rule string) {
	it := b.current()
	if it == nil {
		return
	}
	line("  " + dim(rule))

	b.mu.RLock()
	p := it.p
	b.mu.RUnlock()

	// The background pass may not have reached this paper yet, and "no
	// abstract" would be a lie rather than a fact. One file read is cheap.
	if p == nil {
		if loaded, err := paper.LoadInfo(it.e.LibraryPath); err == nil {
			p = loaded
			b.mu.Lock()
			it.p = loaded
			b.mu.Unlock()
		}
	}

	ident := []string{}
	if it.e.ArxivID != "" {
		ident = append(ident, "arXiv:"+it.e.ArxivID)
	}
	if it.e.DOI != "" {
		ident = append(ident, "doi:"+it.e.DOI)
	}
	if it.e.Journal != "" {
		ident = append(ident, it.e.Journal)
	}
	if p != nil && p.ItemType != "" {
		ident = append(ident, p.ItemType)
	}
	if len(ident) > 0 {
		line("  " + secondary(truncate(strings.Join(ident, "  "+gDot()+"  "), b.w-4)))
	}

	abstract := ""
	if p != nil {
		abstract = p.Abstract
	}
	if abstract == "" {
		abstract = dim("no abstract")
		line("  " + abstract)
	} else {
		for _, l := range wrapLines(abstract, b.w-4, 4) {
			line("  " + secondary(l))
		}
	}

	if len(it.e.UsedIn) > 0 {
		var where []string
		for _, u := range it.e.UsedIn {
			where = append(where, tildeHome(filepath.Dir(u)))
		}
		line("  " + dim("in ") + path(truncate(strings.Join(where, ", "), b.w-8)))
	} else {
		line("  " + dim("attached to no project"))
	}
}

func (b *browser) drawFooter(rule string) {
	line("  " + dim(rule))
	if b.confirm != "" {
		line("  " + bad(gWarn()+" "+b.confirm) + dim("   [y] yes  [n] no"))
		return
	}
	if b.status != "" {
		line("  " + ok(gCheck()) + " " + secondary(b.status))
		return
	}
	keys := []string{
		"↑↓ move", "/ search", "⏎ open", "a attach",
		"y bibtex", "t cite", "n notes", "d delete", "q quit",
	}
	if !unicodeOK {
		keys[0], keys[2] = "jk move", "enter open"
	}
	line("  " + dim(strings.Join(keys, "  ")))
}

// wrap breaks text to width, returning at most max lines with an ellipsis.
func wrapLines(s string, width, maxLines int) []string {
	words := strings.Fields(s)
	var out []string
	cur := ""
	for _, w := range words {
		if cur == "" {
			cur = w
		} else if len(cur)+1+len(w) <= width {
			cur += " " + w
		} else {
			out = append(out, cur)
			cur = w
			if len(out) == maxLines {
				break
			}
		}
	}
	if len(out) < maxLines && cur != "" {
		out = append(out, cur)
	}
	if len(out) == maxLines && len(words) > 0 {
		last := out[len(out)-1]
		if len(last) > width-1 {
			last = last[:width-1]
		}
		out[len(out)-1] = last + glyph("…", "...")
	}
	return out
}

// visibleLen counts cells, ignoring the escape sequences colour adds.
func visibleLen(s string) int {
	n, inEsc := 0, false
	for _, r := range s {
		switch {
		case r == '\x1b':
			inEsc = true
		case inEsc && r == 'm':
			inEsc = false
		case inEsc:
		default:
			n++
		}
	}
	return n
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ── keys ────────────────────────────────────────────────────────────────────

func (b *browser) key(in []byte) {
	b.status = ""

	if b.confirm != "" {
		switch in[0] {
		case 'y', 'Y':
			b.doDelete()
		default:
			b.status = "cancelled"
		}
		b.confirm = ""
		return
	}

	// Escape sequences: arrows arrive as ESC [ A..D, sometimes split across
	// reads. A lone ESC means "leave search", never "quit".
	if in[0] == 0x1b {
		if len(in) == 1 {
			b.typing = false
			return
		}
		if len(in) >= 3 && in[1] == '[' {
			switch in[2] {
			case 'A':
				b.move(-1)
			case 'B':
				b.move(1)
			case '5':
				b.move(-b.listRows())
			case '6':
				b.move(b.listRows())
			}
		}
		return
	}

	if b.typing {
		b.typeKey(in)
		return
	}

	switch in[0] {
	case 'q', 3: // q, ctrl-c
		b.quit = true
	case '/':
		b.typing = true
	case 'j':
		b.move(1)
	case 'k':
		b.move(-1)
	case 'g':
		b.cursor, b.offset = 0, 0
	case 'G':
		b.cursor = len(b.shown) - 1
	case 13, 10: // enter
		b.doOpen()
	case 'a':
		b.doAttach()
	case 'y':
		b.doCopy("bibtex")
	case 't':
		b.doCopy("cite")
	case 'b':
		b.doCopy("abstract")
	case 'n':
		b.doNotes()
	case 'd':
		if it := b.current(); it != nil {
			b.confirm = "forget " + truncate(it.e.Title, 40) + " from the inbox?"
		}
	}
}

func (b *browser) typeKey(in []byte) {
	switch in[0] {
	case 13, 10: // enter leaves search with the filter applied
		b.typing = false
	case 127, 8: // backspace
		if b.query != "" {
			r := []rune(b.query)
			b.query = string(r[:len(r)-1])
			b.refilter()
		}
	case 21: // ctrl-u
		b.query = ""
		b.refilter()
	case 3: // ctrl-c
		b.quit = true
	default:
		if in[0] >= 32 {
			b.query += string(in)
			b.refilter()
		}
	}
}

func (b *browser) move(n int) {
	b.cursor += n
	if b.cursor < 0 {
		b.cursor = 0
	}
	if b.cursor >= len(b.shown) {
		b.cursor = len(b.shown) - 1
	}
}

// ── actions ─────────────────────────────────────────────────────────────────

func (b *browser) doOpen() {
	it := b.current()
	if it == nil {
		return
	}
	pdf := filepath.Join(it.e.LibraryPath, paper.PDFFile)
	if _, err := os.Stat(pdf); err != nil {
		b.status = "no PDF stored for this paper"
		return
	}
	if err := openExternal(pdf); err != nil {
		b.status = err.Error()
		return
	}
	b.status = "opened"
}

func (b *browser) doAttach() {
	it := b.current()
	if it == nil {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		b.status = err.Error()
		return
	}
	p := it.p
	if p == nil {
		if p, err = paper.LoadInfo(it.e.LibraryPath); err != nil {
			b.status = err.Error()
			return
		}
	}
	if _, err := linkIntoProject(it.e.LibraryPath, cwd, p, ""); err != nil {
		b.status = err.Error()
		return
	}
	refreshIndex()
	it.e.UsedIn = append(it.e.UsedIn, filepath.Join(cwd, p.DirName()))
	b.status = "attached to " + tildeHome(cwd)
}

func (b *browser) doCopy(what string) {
	it := b.current()
	if it == nil {
		return
	}
	p := it.p
	if p == nil {
		var err error
		if p, err = paper.LoadInfo(it.e.LibraryPath); err != nil {
			b.status = err.Error()
			return
		}
	}

	var text, label string
	switch what {
	case "bibtex":
		if raw, err := os.ReadFile(filepath.Join(it.e.LibraryPath, paper.BibFile)); err == nil {
			text = string(raw)
		} else {
			text, _ = bib.For(p)
		}
		label = "BibTeX"
	case "cite":
		text, label = citation(p), "title and authors"
	case "abstract":
		if p.Abstract == "" {
			b.status = "no abstract to copy"
			return
		}
		text, label = p.Abstract, "abstract"
	}

	tool, err := toClipboard(text)
	if err != nil {
		b.status = err.Error()
		return
	}
	b.status = label + " copied with " + tool
}

func (b *browser) doNotes() {
	it := b.current()
	if it == nil {
		return
	}
	if len(it.e.UsedIn) == 0 {
		b.status = "no notes yet — attach it to a project first (a)"
		return
	}
	b.status = "notes live in the project: " + tildeHome(it.e.UsedIn[0])
}

// doDelete removes the inbox copy. Project copies survive, because a hardlink
// keeps the bytes alive as long as any name points at them.
func (b *browser) doDelete() {
	it := b.current()
	if it == nil {
		return
	}
	if err := os.RemoveAll(it.e.LibraryPath); err != nil {
		b.status = err.Error()
		return
	}
	refreshIndex()

	idx := b.shown[b.cursor]
	b.all = append(b.all[:idx], b.all[idx+1:]...)
	b.refilter()
	b.status = "forgotten from the inbox"
}

// printPlain is the fallback when either end is redirected, so the command
// stays usable in a pipe.
func (b *browser) printPlain() error {
	for _, i := range b.shown {
		e := b.all[i].e
		fmt.Printf("%s\n", e.Title)
		if e.Authors != "" {
			fmt.Printf("  %s\n", e.Authors)
		}
	}
	return nil
}
