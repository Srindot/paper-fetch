package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/paper"
)

// keys drains one read. A single read can carry several keypresses — typing
// quickly, or holding a key down — and handling only the first drops input.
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
	if btn, x, y, press, n := parseMouse(in); n > 0 {
		b.mouse(btn, x, y, press)
		return n
	}

	if b.help {
		b.help = false // any key closes it
		return 1
	}

	if b.tagEdit != nil {
		return b.tagKey(in)
	}
	if b.cites != nil && b.menu == "" && b.confirm == "" && !b.help {
		return b.citeKey(in)
	}

	if b.menu != "" {
		items := b.menuItems()
		b.menu = ""
		for _, m := range items {
			if m.key == in[0] {
				if err := m.act(); err != nil {
					b.failed(err.Error())
				}
				return 1
			}
		}
		if in[0] == 0x1b {
			return consumeEscape(in)
		}
		return 1
	}

	if b.confirm != "" {
		act := b.onConfirm
		b.confirm, b.onConfirm = "", nil
		if (in[0] == 'y' || in[0] == 'Y') && act != nil {
			act()
		} else {
			b.say("nothing changed")
		}
		return 1
	}

	if b.loc == paneFind && !b.typing && !b.focus && b.pending == 0 {
		// The search tab reads its own query, arrows and ⏎ first.
		if n := b.findKey(in); n > 0 {
			return n
		}
	}
	if in[0] == 0x1b {
		return b.escape(in)
	}
	if b.typing {
		return b.typeKey(in)
	}

	// The second key of a g-chord: gg top, gl library (gi still works), gp
	// projects, gt tags.
	if b.pending == 'g' {
		b.pending = 0
		switch in[0] {
		case 'g':
			b.cursor, b.offset, b.fieldCur, b.detailOff = 0, 0, 0, 0
		case 'l', 'i':
			b.jumpRoot(0)
		case 'p':
			b.jumpRoot(1)
		case 't':
			b.jumpRoot(2)
		case 'd':
			b.jumpRoot(3)
		case 's':
			b.openFind()
		case 'h':
			b.goTo(paneRoot, "")
		}
		return 1
	}

	b.status = ""
	if b.focus {
		return b.focusKey(in)
	}
	if b.loc == paneDigest && b.digestKey(in[0]) {
		return 1
	}

	switch c := in[0]; c {
	case 'q', 3:
		b.quit = true
	case '?':
		b.help = true
	case 'j':
		b.move(1)
	case 'k':
		b.move(-1)
	case 'l', 13, 10:
		b.enter()
	case 'h':
		b.back()
	case 'g':
		b.pending = 'g'
	case 'G':
		b.cursor = b.rowCount() - 1
	case 4: // ctrl-d
		b.move(b.listRows() / 2)
	case 21: // ctrl-u
		b.move(-b.listRows() / 2)
	case 12: // ctrl-l
		b.forceFull = true
	case 9: // tab
		b.jumpRoot((b.rootFor() + 1) % len(rootNames))
	case '/':
		if b.loc == paneRoot {
			b.jumpRoot(0) // the roots are no list to filter: filter the library
		}
		b.typing = true
	case 'S':
		b.openSearch() // everything published, not just yours
	case 's':
		b.openFind()
	case ',':
		b.sort = (b.sort + 1) % sortMode(len(sortNames))
		b.refilter()
		b.say("sorted by " + sortNames[b.sort])
	case 'o':
		b.doOpen()
	case 'O':
		if b.current() != nil {
			b.menu = "open"
		}
	case 'y':
		if len(b.targets()) > 0 {
			b.menu = "yank"
		}
	case 'a':
		b.doAttach()
	case 'r':
		b.cycleStatus()
	case 't':
		if b.listingPapers() {
			b.openTagEditor()
		}
	case 'c':
		if b.listingPapers() {
			b.openCites(tabRefs)
		}
	case 'w':
		if b.listingPapers() {
			b.openCites(tabAuthors)
		}
	case '0', '1', '2', '3', '4', '5':
		if b.listingPapers() {
			b.setRating(int(c - '0'))
		}
	case ' ':
		b.toggleMark()
	case 1: // ctrl-a
		b.markAll()
	case 'p':
		b.togglePage()
	case 'n':
		b.doNotes()
	case 'e':
		b.doEditInfo()
	case 'R':
		b.reload()
		b.say("reloaded from disk")
	case 'd':
		b.askDelete()
	}
	return 1
}

// focusKey handles keys while the cursor is in the preview, moving between
// the fields of one paper.
func (b *browser) focusKey(in []byte) int {
	n := len(b.fieldsOfCurrent())
	switch in[0] {
	case 'q', 3:
		b.quit = true
	case '?':
		b.help = true
	case 'j':
		if b.fieldCur < n-1 {
			b.fieldCur++
		}
	case 'k':
		if b.fieldCur > 0 {
			b.fieldCur--
		}
	case 'g':
		b.pending = 'g'
	case 'G':
		b.fieldCur = n - 1
	case 4:
		b.fieldCur = minInt(n-1, b.fieldCur+5)
	case 21:
		b.fieldCur = maxInt(0, b.fieldCur-5)
	case 'h':
		b.focus = false
	case 'y':
		b.copyField()
	case 'l', 13, 10:
		b.openField()
	case 'o':
		b.doOpen()
	case 'O':
		b.menu = "open"
	case 'n':
		b.doNotes()
	case 'e':
		b.doEditInfo()
	case 'r':
		b.cycleStatus()
	case 't':
		b.openTagEditor()
	case 'c':
		b.focus = false
		b.openCites(tabRefs)
	case 'w':
		b.focus = false
		b.openCites(tabAuthors)
	case 'S':
		b.openSearch()
	case 's':
		b.focus = false
		b.openFind()
	case '0', '1', '2', '3', '4', '5':
		b.setRating(int(in[0] - '0'))
	case 'p':
		b.togglePage()
	case '/':
		b.focus = false
		b.typing = true
	}
	return 1
}

func (b *browser) fieldsOfCurrent() []field {
	if it := b.current(); it != nil {
		return b.fields(it)
	}
	return nil
}

func (b *browser) copyField() {
	fs := b.fieldsOfCurrent()
	if b.fieldCur >= len(fs) {
		return
	}
	f := fs[b.fieldCur]
	tool, err := toClipboard(f.value)
	if err != nil {
		b.failed(err.Error())
		return
	}
	b.say(f.label + " copied · " + tool)
}

func (b *browser) openField() {
	fs := b.fieldsOfCurrent()
	if b.fieldCur >= len(fs) {
		return
	}
	f := fs[b.fieldCur]
	switch {
	case f.open != nil:
		b.report(f.open(), "opened "+f.label)
	case f.link != "":
		b.openLink(f.link)
	default:
		b.say(f.label + " has nothing to open — y copies it")
	}
}

// consumeEscape measures an escape sequence so it can be skipped whole.
func consumeEscape(in []byte) int {
	if len(in) < 2 || (in[1] != '[' && in[1] != 'O') {
		return 1
	}
	for i := 2; i < len(in); i++ {
		if in[i] >= 0x40 && in[i] <= 0x7e {
			return i + 1
		}
	}
	return len(in)
}

// escape handles ESC and the sequences that start with it.
func (b *browser) escape(in []byte) int {
	if len(in) == 1 {
		switch {
		case b.typing:
			b.typing = false
		case b.focus:
			b.focus = false
		case b.query != "":
			b.query = ""
			b.refilter()
		case b.pin != nil:
			b.back() // to the search that found these papers
		case len(b.marks) > 0:
			b.marks = map[string]bool{}
			b.say("marks cleared")
		default:
			b.back()
		}
		return 1
	}
	if in[1] != '[' && in[1] != 'O' {
		return 2
	}
	if len(in) < 3 {
		return len(in)
	}
	size := consumeEscape(in)
	if b.typing && in[2] != 'A' && in[2] != 'B' {
		return size
	}
	if b.focus {
		switch in[2] {
		case 'A':
			b.focusKey([]byte{'k'})
		case 'B':
			b.focusKey([]byte{'j'})
		case 'C':
			b.openField()
		case 'D':
			b.focus = false
		}
		return size
	}
	switch in[2] {
	case 'A':
		b.move(-1)
	case 'B':
		b.move(1)
	case 'C':
		b.enter()
	case 'D':
		b.back()
	case 'Z': // shift-tab
		b.jumpRoot((b.rootFor() + len(rootNames) - 1) % len(rootNames))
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

func (b *browser) typeKey(in []byte) int {
	switch in[0] {
	case 13, 10:
		b.typing = false
	case 127, 8:
		if b.query != "" {
			r := []rune(b.query)
			b.query = string(r[:len(r)-1])
			b.refilter()
		}
	case 21: // ctrl-u
		b.query = ""
		b.refilter()
	case 23: // ctrl-w: delete a word
		r := []rune(b.query)
		i := len(r)
		for i > 0 && r[i-1] == ' ' {
			i--
		}
		for i > 0 && r[i-1] != ' ' {
			i--
		}
		b.query = string(r[:i])
		b.refilter()
	case 3:
		b.quit = true
	default:
		if in[0] >= 32 {
			r, size := utf8.DecodeRune(in)
			if r != utf8.RuneError || size > 1 {
				b.query += string(r)
				b.cursor, b.offset = 0, 0
				b.refilter()
				return size
			}
		}
	}
	return 1
}

func (b *browser) say(s string)    { b.status, b.statusBad = s, false }
func (b *browser) failed(s string) { b.status, b.statusBad = s, true }

func (b *browser) move(n int) {
	b.cursor += n
	b.clampCursor()
	b.fieldCur, b.detailOff = 0, 0
}

// rootFor names the root the current view lives under.
func (b *browser) rootFor() int {
	switch b.loc {
	case paneProjects, paneProject:
		return 1
	case paneTags, paneTag:
		return 2
	case paneDigest:
		return 3
	case paneFind:
		return rootSearch
	case paneRoot:
		return b.cursor
	}
	return 0
}

func (b *browser) jumpRoot(i int) {
	b.rootCur = i
	b.focus = false
	b.goTo(rootPanes[i], "")
	if rootPanes[i] == paneDigest {
		b.openDigest(false)
	}
	if rootPanes[i] == paneFind {
		if b.find == nil {
			b.find = &finder{}
		}
		b.findSelect()
		b.find.typing = strings.TrimSpace(b.find.query) == "" // nothing searched yet: type
	}
}

// enter goes one level in. On a paper it moves the cursor into the preview,
// where each field can be copied or opened on its own; o opens the PDF.
func (b *browser) enter() {
	switch b.loc {
	case paneRoot:
		b.jumpRoot(b.cursor)
	case paneProjects:
		if b.cursor < len(b.shownProjects) {
			b.goTo(paneProject, b.shownProjects[b.cursor].dir)
		}
	case paneTags:
		if b.cursor < len(b.shownTags) {
			b.goTo(paneTag, b.shownTags[b.cursor].name)
		}
	default:
		if b.current() != nil {
			b.focus, b.fieldCur, b.detailOff = true, 0, 0
		}
	}
}

func (b *browser) back() {
	if b.focus {
		b.focus = false
		return
	}
	switch b.loc {
	case paneLibrary, paneProjects, paneTags, paneDigest, paneFind:
		if b.pin != nil {
			// From an author's papers back to the search that found them.
			b.pin = nil
			b.loc = paneFind
			b.rootCur = rootSearch
			b.cursor, b.offset = 0, 0
			b.findSelect()
			return
		}
		root := b.rootFor()
		b.goTo(paneRoot, "")
		b.cursor = root
	case paneProject:
		scope := b.scope
		b.goTo(paneProjects, "")
		for i, pr := range b.shownProjects {
			if pr.dir == scope {
				b.cursor = i
			}
		}
	case paneTag:
		scope := b.scope
		b.goTo(paneTags, "")
		for i, t := range b.shownTags {
			if t.name == scope {
				b.cursor = i
			}
		}
	}
}

func (b *browser) goTo(p pane, scope string) {
	if p != b.loc || scope != b.scope {
		// A filter belongs to the list it was typed in, as in yazi.
		b.query, b.typing, b.pin = "", false, nil
	}
	b.loc, b.scope = p, scope
	b.cursor, b.offset, b.fieldCur, b.detailOff = 0, 0, 0, 0
	b.refilter()
}

func (b *browser) togglePage() {
	if !b.graphics {
		b.failed("this terminal cannot draw images — kitty, WezTerm or Ghostty can")
		return
	}
	b.hidePage = !b.hidePage
	if b.hidePage {
		b.say("page preview off")
	} else {
		b.say("page preview on")
	}
}

// ── marks ───────────────────────────────────────────────────────────────────

func (b *browser) toggleMark() {
	it := b.current()
	if it == nil {
		return
	}
	k := it.e.LibraryPath
	if b.marks[k] {
		delete(b.marks, k)
	} else {
		b.marks[k] = true
	}
	b.cursor++
	b.clampCursor()
	b.say(plural(len(b.marks), "paper") + " marked · y copies them all · a attaches them all · esc clears")
}

func (b *browser) markAll() {
	if !b.listingPapers() {
		return
	}
	for _, idx := range b.shown {
		b.marks[b.all[idx].e.LibraryPath] = true
	}
	b.say(plural(len(b.marks), "paper") + " marked")
}

// ── reading state ───────────────────────────────────────────────────────────

func (b *browser) cycleStatus() {
	its := b.targets()
	if len(its) == 0 {
		return
	}
	next := nextStatus(its[0].e.Status)
	for _, it := range its {
		if err := paper.SetField(it.e.LibraryPath, "status", next); err != nil {
			b.failed(err.Error())
			return
		}
		it.e.Status = next
		b.forgetPaper(it)
	}
	refreshIndex()
	label := next
	if label == "" {
		label = "no reading status"
	}
	b.say(statusGlyph(next) + " " + label + b.forHowMany(its))
}

func nextStatus(s string) string {
	for i, v := range paper.Statuses {
		if v == s {
			return paper.Statuses[(i+1)%len(paper.Statuses)]
		}
	}
	return paper.Statuses[1]
}

func (b *browser) setRating(n int) {
	its := b.targets()
	if len(its) == 0 {
		return
	}
	v := ""
	if n > 0 {
		v = strconv.Itoa(n)
	}
	for _, it := range its {
		if err := paper.SetField(it.e.LibraryPath, "rating", v); err != nil {
			b.failed(err.Error())
			return
		}
		it.e.Rating = n
		b.forgetPaper(it)
	}
	refreshIndex()
	if n == 0 {
		b.say("rating cleared" + b.forHowMany(its))
		return
	}
	b.say(stars(n) + b.forHowMany(its))
}

func (b *browser) forHowMany(its []*item) string {
	if len(its) > 1 {
		return fmt.Sprintf(" · %d papers", len(its))
	}
	return ""
}

// forgetPaper drops the cached record so the next draw reads the new one.
func (b *browser) forgetPaper(it *item) {
	b.mu.Lock()
	it.p = nil
	b.mu.Unlock()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// ── actions ─────────────────────────────────────────────────────────────────

func (b *browser) doOpen() {
	it := b.current()
	if it == nil {
		return
	}
	pdf := filepath.Join(it.e.LibraryPath, paper.PDFFile)
	if _, err := os.Stat(pdf); err != nil {
		b.failed("no PDF stored for this paper")
		return
	}
	if err := openPDF(pdf); err != nil {
		b.failed(err.Error())
		return
	}
	// Opening something you had not started means you are reading it now.
	// Only those two states move; a paper marked read stays read.
	if it.e.Status == "" || it.e.Status == "to-read" {
		if err := paper.SetField(it.e.LibraryPath, "status", "reading"); err == nil {
			it.e.Status = "reading"
			b.forgetPaper(it)
			refreshIndex()
			b.say("opened · marked reading · " + clipText(it.e.Title, 40))
			return
		}
	}
	msg := "opened " + clipText(it.e.Title, 50)
	if sp, ok := b.spot(it); ok && sp.Page > 1 {
		msg += fmt.Sprintf(" · Okular resumes at p. %d", sp.Page)
	}
	b.say(msg)
}

// doAttach links the marked papers, or the one under the cursor, into the
// directory you launched from.
func (b *browser) doAttach() {
	its := b.targets()
	if len(its) == 0 {
		return
	}
	done := 0
	for _, it := range its {
		already := false
		for _, u := range it.e.UsedIn {
			if projectOf(u) == b.cwd {
				already = true
			}
		}
		if already {
			continue
		}
		p, err := b.paperFor(it)
		if err != nil {
			b.failed(err.Error())
			return
		}
		if _, err := linkIntoProject(it.e.LibraryPath, b.cwd, p, ""); err != nil {
			b.failed(err.Error())
			return
		}
		it.e.UsedIn = append(it.e.UsedIn, filepath.Join(shelfOf(b.cwd), p.DirName()))
		done++
	}
	refreshIndex()
	b.buildProjects()
	b.marks = map[string]bool{}
	switch {
	case done == 0:
		b.say("already on " + filepath.Base(b.cwd) + "'s shelf")
	case done == 1:
		b.say("attached to " + filepath.Base(b.cwd))
	default:
		b.say(fmt.Sprintf("%d papers attached to %s", done, filepath.Base(b.cwd)))
	}
}

func (b *browser) doNotes() {
	it := b.current()
	if it == nil {
		return
	}
	n := b.notesPath(it)
	if n == "" {
		b.failed("notes live in a project — press a to attach it here first")
		return
	}
	if _, err := os.Stat(n); err != nil {
		_ = os.WriteFile(n, []byte("# "+it.e.Title+"\n\n"), 0o644)
	}
	b.report(b.editFile(n), "notes saved · "+filepath.Base(projectOf(filepath.Dir(n))))
}

func (b *browser) doEditInfo() {
	it := b.current()
	if it == nil {
		return
	}
	if err := b.editFile(filepath.Join(it.e.LibraryPath, paper.InfoFile)); err != nil {
		b.failed(err.Error())
		return
	}
	refreshIndex()
	b.reload()
	b.say("record updated")
}

func lowerMeta(e index.Entry) string {
	s := e.Title + " " + e.Authors + " " + e.Journal + " " + e.DOI + " " + e.ArxivID
	if e.Year > 0 {
		s += " " + strconv.Itoa(e.Year)
	}
	for _, t := range e.Tags {
		s += " " + t
	}
	for _, k := range e.Keywords {
		s += " " + k
	}
	return toLower(s)
}

func toLower(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'A' && r <= 'Z' {
			b[i] = r + 32
		}
	}
	return string(b)
}

func (b *browser) reload() {
	ix, err := index.Load()
	if err != nil {
		b.failed(err.Error())
		return
	}
	keep := ""
	if it := b.current(); it != nil {
		keep = it.e.LibraryPath
	}
	b.mu.Lock()
	b.all = b.all[:0]
	for _, e := range ix.Entries {
		b.all = append(b.all, &item{e: e, meta: lowerMeta(e)})
	}
	b.loaded = 0
	b.gen++
	b.mu.Unlock()
	b.buildProjects()
	b.buildTags()
	b.refilter()
	for i, idx := range b.shown {
		if b.all[idx].e.LibraryPath == keep {
			b.cursor = i
		}
	}
	go b.loadBodies()
}
func (b *browser) askDelete() {
	it := b.current()
	if it == nil {
		return
	}
	title := "“" + clipText(it.e.Title, 36) + "”"

	if b.loc == paneProject {
		copyDir := ""
		for _, u := range it.e.UsedIn {
			if projectOf(u) == b.scope {
				copyDir = u
			}
		}
		if copyDir == "" {
			return
		}
		q := "remove " + title + " from " + filepath.Base(b.scope) + "?"
		if n := notesWritten(copyDir); n > 0 {
			q += "  its notes.md (" + plural(n, "line") + ") goes too"
		}
		b.confirm = q
		b.onConfirm = func() {
			if err := removeFromProject(it.e.LibraryPath, copyDir); err != nil {
				b.failed(err.Error())
				return
			}
			b.reload()
			b.say("removed from " + filepath.Base(b.scope) + " — still in the library")
		}
		return
	}

	q := "forget " + title + " from the library?"
	switch n := len(it.e.UsedIn); {
	case n == 1:
		q += "  the copy in 1 project stays"
	case n > 1:
		q += fmt.Sprintf("  the copies in %d projects stay", n)
	}
	b.confirm = q
	b.onConfirm = b.doDelete
}
func (b *browser) doDelete() {
	it := b.current()
	if it == nil {
		return
	}
	if err := os.RemoveAll(it.e.LibraryPath); err != nil {
		b.failed(err.Error())
		return
	}
	refreshIndex()
	b.reload()
	b.say("forgotten — project copies are untouched")
}
