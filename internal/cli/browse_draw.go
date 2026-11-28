package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/paper"
)

// line writes one row of the alt screen. Raw mode means we supply the carriage
// return ourselves, and clearLine stops a previous longer row showing through.
func line(s string) { fmt.Print(s + clearLine + "\r\n") }

func (b *browser) draw() {
	fmt.Print(homeCursor + clearBelow)

	line("")
	b.drawHeader()
	b.drawTabs()

	if b.typing || b.query != "" {
		caret := " "
		if b.typing {
			caret = accent(gBullet())
		}
		q := b.query
		if b.typing {
			q += dim(glyph("▏", "_"))
		}
		line("  " + caret + " " + q)
		line("")
	}

	if b.rowCount() == 0 {
		line("")
		line("  " + secondary(b.emptyMessage()))
		line("")
		b.drawFooter()
		return
	}

	rows := b.listRows()
	if b.cursor < b.offset {
		b.offset = b.cursor
	}
	if b.cursor >= b.offset+rows {
		b.offset = b.cursor - rows + 1
	}

	if b.listingProjects() {
		for i := b.offset; i < len(b.projects) && i < b.offset+rows; i++ {
			b.drawProjectRow(b.projects[i], i == b.cursor)
		}
	} else {
		for i := b.offset; i < len(b.shown) && i < b.offset+rows; i++ {
			b.drawRow(b.all[b.shown[i]], i == b.cursor)
		}
	}

	b.drawScrollHint(rows)
	if !b.listingProjects() {
		b.drawDetail()
	}
	b.drawFooter()
}

// drawHeader is the title line and the count, pushed to opposite edges.
func (b *browser) drawHeader() {
	right := ""
	b.mu.RLock()
	loaded := b.loaded
	b.mu.RUnlock()
	if loaded < len(b.all) {
		right = dim(fmt.Sprintf("indexing %d/%d", loaded, len(b.all)))
	} else if b.listingProjects() {
		right = secondary(plural(len(b.projects), "project"))
	} else {
		right = secondary(plural(len(b.shown), "paper"))
	}

	left := "  " + bold("fetchpaper")
	if b.scope != "" {
		left += "  " + dim(glyph("›", ">")) + "  " + accent(filepath.Base(b.scope))
	}
	pad := maxInt(1, b.w-visibleLen(left)-visibleLen(right)-2)
	line(left + strings.Repeat(" ", pad) + right)
	line("")
}

// drawTabs paints the three views with an underline that sits beneath the
// active one, which is how a tab strip reads without drawing boxes.
func (b *browser) drawTabs() {
	here := 0
	for _, it := range b.all {
		if inScope(it, b.cwd) {
			here++
		}
	}
	labels := []string{
		"inbox",
		fmt.Sprintf("here %d", here),
		fmt.Sprintf("projects %d", len(b.projects)),
	}

	const gap = 4
	var row strings.Builder
	row.WriteString("  ")
	activeStart, activeWidth := 0, 0
	col := 2
	for i, lab := range labels {
		if i > 0 {
			row.WriteString(strings.Repeat(" ", gap))
			col += gap
		}
		if tabID(i) == b.tab {
			activeStart, activeWidth = col, len(lab)
			row.WriteString(accent(lab))
		} else {
			row.WriteString(dim(lab))
		}
		col += len(lab)
	}
	line(row.String())

	// The rule: heavy and coloured under the active tab, hairline elsewhere.
	heavy, light := glyph("━", "="), glyph("─", "-")
	var rule strings.Builder
	rule.WriteString("  ")
	for i := 2; i < b.w-2; i++ {
		if i >= activeStart && i < activeStart+activeWidth {
			rule.WriteString(accent(heavy))
		} else {
			rule.WriteString(dim(light))
		}
	}
	line(rule.String())
}

func (b *browser) emptyMessage() string {
	switch {
	case b.query != "":
		return "Nothing matches."
	case b.tab == tabHere:
		return "No papers cited from this directory yet — open the inbox and press a."
	case b.tab == tabProjects:
		return "No project holds a paper yet."
	}
	return "The inbox is empty — save something from your browser."
}

// drawScrollHint says how much is above and below, so a long list does not
// feel like it ends where the screen does.
func (b *browser) drawScrollHint(rows int) {
	total := b.rowCount()
	if total <= rows {
		return
	}
	below := total - (b.offset + rows)
	var parts []string
	if b.offset > 0 {
		parts = append(parts, fmt.Sprintf("%s %d above", glyph("▲", "^"), b.offset))
	}
	if below > 0 {
		parts = append(parts, fmt.Sprintf("%s %d below", glyph("▼", "v"), below))
	}
	if len(parts) > 0 {
		line("    " + dim(strings.Join(parts, "   ")))
	}
}

func (b *browser) drawProjectRow(pr project, selected bool) {
	marker := "  "
	label := elideLeft(tildeHome(pr.dir), b.w-20)
	if selected {
		marker = accent(glyph("▌", "|")) + " "
		label = bold(label)
	} else {
		label = secondary(label)
	}
	count := dim(plural(pr.count, "paper"))
	pad := maxInt(1, b.w-6-visibleLen(label)-visibleLen(count))
	line(marker + label + strings.Repeat(" ", pad) + count)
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
	pad := maxInt(1, b.w-6-visibleLen(truncate(e.Title, b.w-16))-visibleLen(right))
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
func (b *browser) drawDetail() {
	it := b.current()
	if it == nil {
		return
	}
	line("")
	line("  " + dim(strings.Repeat(glyph("─", "-"), b.w-4)))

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
		line("  " + dim("in ") + path(elideLeft(strings.Join(where, ", "), b.w-8)))
	} else {
		line("  " + dim("attached to no project"))
	}
}

func (b *browser) drawFooter() {
	line("")
	if b.confirm != "" {
		line("  " + bad(gWarn()+" "+b.confirm) + dim("   [y] yes  [n] no"))
		return
	}
	if b.status != "" {
		line("  " + ok(gCheck()) + " " + secondary(b.status))
		return
	}
	var keys []string
	switch {
	case b.listingProjects():
		keys = []string{"↑↓ move", "⏎ open project", "tab view", "q quit"}
	case b.scope != "":
		keys = []string{"↑↓ move", "/ search", "⏎ open", "y bibtex", "t cite", "esc back", "q quit"}
	default:
		keys = []string{"↑↓ move", "/ search", "⏎ open", "a attach",
			"y bibtex", "t cite", "d forget", "tab view", "q quit"}
	}
	if !unicodeOK {
		for i, k := range keys {
			k = strings.ReplaceAll(k, "↑↓", "jk")
			keys[i] = strings.ReplaceAll(k, "⏎", "enter")
		}
	}
	// Drop hints from the right rather than wrapping the line, which would
	// push the whole view up a row.
	hint := strings.Join(keys, "   ")
	for len(keys) > 2 && visibleLen(hint)+4 > b.w {
		keys = keys[:len(keys)-1]
		hint = strings.Join(keys, "   ") + "   " + glyph("…", "...")
	}
	line("  " + dim(hint))
}

// elideLeft shortens a path from the front, because the last components are
// the ones that tell you which project this is.
func elideLeft(p string, width int) string {
	if len(p) <= width || width < 8 {
		return p
	}
	parts := strings.Split(p, string(filepath.Separator))
	for i := 1; i < len(parts); i++ {
		cand := glyph("…", "...") + string(filepath.Separator) +
			strings.Join(parts[i:], string(filepath.Separator))
		if len(cand) <= width {
			return cand
		}
	}
	return glyph("…", "...") + p[len(p)-width+1:]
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

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ── keys ────────────────────────────────────────────────────────────────────

// keys drains one read. A single read can carry several keypresses — typing
// quickly, or holding an arrow key — and handling only the first makes the UI
// feel like it drops input.
func (b *browser) keys(in []byte) {
	for len(in) > 0 && !b.quit {
		n := b.key(in)
		if n < 1 {
			n = 1
		}
		if n > len(in) {
			n = len(in)
		}
		in = in[n:]
	}
}

// key handles one keypress and reports how many bytes it consumed.
func (b *browser) key(in []byte) int {
	b.status = ""

	if b.confirm != "" {
		switch in[0] {
		case 'y', 'Y':
			b.doDelete()
		default:
			b.status = "cancelled"
		}
		b.confirm = ""
		return 1
	}

	// Escape sequences: arrows arrive as ESC [ A..D, sometimes split across
	// reads. A lone ESC means "back out one step", never "quit".
	if in[0] == 0x1b {
		if len(in) == 1 {
			switch {
			case b.typing:
				b.typing = false
			case b.scope != "":
				b.openScope("")
			}
			return 1
		}
		if in[1] != '[' {
			return 2
		}
		// CSI: either ESC [ <letter>, or ESC [ <digits> ~ for page keys.
		size := 3
		if len(in) > 2 && in[2] >= '0' && in[2] <= '9' {
			for size = 3; size < len(in); size++ {
				if in[size-1] == '~' {
					break
				}
			}
		}
		if len(in) < 3 {
			return len(in)
		}
		switch in[2] {
		case 'Z': // shift-tab
			b.switchTab(b.tab - 1)
		case 'A':
			b.move(-1)
		case 'B':
			b.move(1)
		case '5':
			b.move(-b.listRows())
		case '6':
			b.move(b.listRows())
		case 'H':
			b.cursor, b.offset = 0, 0
		case 'F':
			b.cursor = b.rowCount() - 1
		}
		return size
	}

	if b.typing {
		return b.typeKey(in)
	}

	switch in[0] {
	case 'q', 3: // q, ctrl-c
		b.quit = true
	case 9: // tab
		b.switchTab(b.tab + 1)
	case '1':
		b.switchTab(tabInbox)
	case '2':
		b.switchTab(tabHere)
	case '3':
		b.switchTab(tabProjects)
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
		if b.listingProjects() {
			if b.cursor < len(b.projects) {
				b.openScope(b.projects[b.cursor].dir)
			}
			return 1
		}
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
	return 1
}

func (b *browser) typeKey(in []byte) int {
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
		// Take one rune, not the whole read: the rest may be further keys.
		if in[0] >= 32 {
			r, size := utf8.DecodeRune(in)
			if r != utf8.RuneError || size > 1 {
				b.query += string(r)
				b.refilter()
				return size
			}
		}
	}
	return 1
}

func (b *browser) move(n int) {
	b.cursor += n
	if b.cursor < 0 {
		b.cursor = 0
	}
	if b.cursor >= b.rowCount() {
		b.cursor = b.rowCount() - 1
	}
}

// switchTab changes view, wrapping at both ends and leaving any opened
// project behind.
func (b *browser) switchTab(t tabID) {
	if t < tabInbox {
		t = tabProjects
	}
	if t > tabProjects {
		t = tabInbox
	}
	b.tab, b.scope, b.cursor, b.offset = t, "", 0, 0
	b.refilter()
}

// openScope opens a project from the projects tab, or closes it again.
func (b *browser) openScope(dir string) {
	b.scope, b.cursor, b.offset = dir, 0, 0
	b.refilter()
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
