package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/srindot/paper-fetch/internal/bib"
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
	if b.help {
		b.help = false // any key closes it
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

	if in[0] == 0x1b {
		return b.escape(in)
	}
	if b.typing {
		return b.typeKey(in)
	}
	b.status = ""

	switch in[0] {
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
		b.cursor, b.offset = 0, 0
	case 'G':
		b.cursor = b.rowCount() - 1
	case 4: // ctrl-d
		b.move(b.listRows() / 2)
	case 21: // ctrl-u
		b.move(-b.listRows() / 2)
	case '1':
		b.goTo(paneInbox, "")
		b.rootCur = 0
	case '2':
		b.goTo(paneProjects, "")
		b.rootCur = 1
	case 9: // tab
		if b.loc == paneInbox {
			b.goTo(paneProjects, "")
			b.rootCur = 1
		} else {
			b.goTo(paneInbox, "")
			b.rootCur = 0
		}
	case '/':
		b.typing = true
		if b.loc == paneRoot || b.loc == paneProjects {
			b.goTo(paneInbox, "") // search finds papers, so go where papers are
			b.rootCur = 0
		}
	case 's':
		b.sort = (b.sort + 1) % sortMode(len(sortNames))
		b.refilter()
		b.say("sorted by " + sortNames[b.sort])
	case 'p':
		if !b.graphics {
			b.failed("this terminal cannot draw images — kitty, WezTerm or Ghostty can")
			break
		}
		b.hidePage = !b.hidePage
		if b.hidePage {
			b.say("page preview off")
		} else {
			b.say("page preview on")
		}
	case 'o':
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

// escape handles ESC and the sequences that start with it.
func (b *browser) escape(in []byte) int {
	if len(in) == 1 {
		switch {
		case b.typing:
			b.typing = false
		case b.query != "":
			b.query = ""
			b.refilter()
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
	size := 3
	if in[2] >= '0' && in[2] <= '9' {
		for size = 3; size < len(in) && in[size-1] != '~'; size++ {
		}
	}
	if b.typing && in[2] != 'A' && in[2] != 'B' {
		return size
	}
	switch in[2] {
	case 'A':
		b.move(-1)
	case 'B':
		b.move(1)
	case 'C':
		if !b.typing {
			b.enter()
		}
	case 'D':
		if !b.typing {
			b.back()
		}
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
}

// enter descends. A paper has nothing below it, so on a paper it opens the
// PDF — which is what you wanted from the paper anyway.
func (b *browser) enter() {
	switch b.loc {
	case paneRoot:
		b.rootCur = b.cursor
		if b.cursor == 0 {
			b.goTo(paneInbox, "")
		} else {
			b.goTo(paneProjects, "")
		}
	case paneProjects:
		if b.cursor < len(b.projects) {
			b.goTo(paneProject, b.projects[b.cursor].dir)
		}
	default:
		b.doOpen()
	}
}

func (b *browser) back() {
	switch b.loc {
	case paneInbox, paneProjects:
		b.goTo(paneRoot, "")
		b.cursor = b.rootCur
	case paneProject:
		scope := b.scope
		b.goTo(paneProjects, "")
		for i, pr := range b.projects {
			if pr.dir == scope {
				b.cursor = i
			}
		}
	}
}

func (b *browser) goTo(p pane, scope string) {
	b.loc, b.scope = p, scope
	b.cursor, b.offset = 0, 0
	b.refilter()
}

// reload rereads the index from disk, keeping your place where it can.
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
	b.refilter()
	for i, idx := range b.shown {
		if b.all[idx].e.LibraryPath == keep {
			b.cursor = i
		}
	}
	go b.loadBodies()
}

func lowerMeta(e index.Entry) string {
	s := e.Title + " " + e.Authors + " " + e.Journal + " " + e.DOI + " " + e.ArxivID
	for _, t := range e.Tags {
		s += " " + t
	}
	return toLower(s)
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
	b.say("opened " + clipText(it.e.Title, 50))
}

func (b *browser) doAttach() {
	it := b.current()
	if it == nil {
		return
	}
	p, err := b.paperFor(it)
	if err != nil {
		b.failed(err.Error())
		return
	}
	for _, u := range it.e.UsedIn {
		if projectOf(u) == b.cwd {
			b.say("already attached to " + filepath.Base(b.cwd))
			return
		}
	}
	if _, err := linkIntoProject(it.e.LibraryPath, b.cwd, p, ""); err != nil {
		b.failed(err.Error())
		return
	}
	refreshIndex()
	it.e.UsedIn = append(it.e.UsedIn, filepath.Join(shelfOf(b.cwd), p.DirName()))
	b.buildProjects()
	b.say("attached to " + filepath.Base(b.cwd))
}

func (b *browser) doCopy(what string) {
	it := b.current()
	if it == nil {
		return
	}
	p, err := b.paperFor(it)
	if err != nil {
		b.failed(err.Error())
		return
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
			b.failed("no abstract to copy")
			return
		}
		text, label = p.Abstract, "abstract"
	}
	tool, err := toClipboard(text)
	if err != nil {
		b.failed(err.Error())
		return
	}
	b.say(label + " copied · " + tool)
}

// doNotes edits the notes for this paper. Notes belong to a project, so the
// copy in the project you are browsing wins, then the one in the directory you
// launched from, then any.
func (b *browser) doNotes() {
	it := b.current()
	if it == nil {
		return
	}
	if len(it.e.UsedIn) == 0 {
		b.failed("notes live in a project — press a to attach it here first")
		return
	}
	target := it.e.UsedIn[0]
	for _, u := range it.e.UsedIn {
		if d := projectOf(u); d == b.scope || d == b.cwd {
			target = u
			break
		}
	}
	notes := filepath.Join(target, paper.NotesFile)
	if _, err := os.Stat(notes); err != nil {
		_ = os.WriteFile(notes, []byte("# "+it.e.Title+"\n\n"), 0o644)
	}
	if err := b.editFile(notes); err != nil {
		b.failed(err.Error())
		return
	}
	b.say("notes saved · " + filepath.Base(projectOf(target)))
}

// doEditInfo opens the record itself. info.yaml is yours to edit; the tool
// never rewrites it, so what you change here stays changed.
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

// askDelete means what the place you are standing suggests: inside a project,
// take the paper off that project's shelf; in the inbox, forget it entirely.
// Either way the question says exactly what will happen.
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
			b.say("removed from " + filepath.Base(b.scope) + " — still in the inbox")
		}
		return
	}

	q := "forget " + title + " from the inbox?"
	switch n := len(it.e.UsedIn); {
	case n == 1:
		q += "  the copy in 1 project stays"
	case n > 1:
		q += fmt.Sprintf("  the copies in %d projects stay", n)
	}
	b.confirm = q
	b.onConfirm = b.doDelete
}

// doDelete removes the inbox copy. Project copies survive: a hardlink keeps
// the bytes alive while any name points at them.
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

func toLower(s string) string {
	b := []rune(s)
	for i, r := range b {
		if r >= 'A' && r <= 'Z' {
			b[i] = r + 32
		}
	}
	return string(b)
}
