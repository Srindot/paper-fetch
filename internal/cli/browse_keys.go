package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/paper"
)

// keys drains one read. A single read can carry several keypresses — typing
// quickly, or holding a key down — and handling only the first makes the
// interface feel like it drops input.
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
		if in[0] == 'y' || in[0] == 'Y' {
			b.doDelete()
		} else {
			b.status = "cancelled"
		}
		b.confirm = ""
		return 1
	}

	if in[0] == 0x1b {
		if len(in) == 1 {
			if b.typing {
				b.typing = false
			} else {
				b.back()
			}
			return 1
		}
		if in[1] != '[' {
			return 2
		}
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
		case 'A':
			b.move(-1)
		case 'B':
			b.move(1)
		case 'C':
			b.enter()
		case 'D':
			b.back()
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
	case 'j':
		b.move(1)
	case 'k':
		b.move(-1)
	case 'l', 13, 10: // l, enter
		b.enter()
	case 'h':
		b.back()
	case 'g':
		b.cursor, b.offset = 0, 0
	case 'G':
		b.cursor = b.rowCount() - 1
	case '/':
		b.typing = true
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
	case 'd':
		if it := b.current(); it != nil {
			b.confirm = "forget " + truncate(it.e.Title, 36) + " from the inbox?"
		}
	}
	return 1
}

func (b *browser) typeKey(in []byte) int {
	switch in[0] {
	case 13, 10: // enter keeps the filter and leaves the field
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
	case 3:
		b.quit = true
	default:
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

// enter descends. On a paper there is nothing below, so it opens the PDF —
// which is what you wanted from the paper anyway.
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
		b.goTo(paneProjects, "")
		for i, pr := range b.projects {
			if pr.dir == b.scope {
				b.cursor = i
			}
		}
		b.scope = ""
	}
}

func (b *browser) goTo(p pane, scope string) {
	b.loc, b.scope = p, scope
	b.cursor, b.offset = 0, 0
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
	p, err := b.paperFor(it)
	if err != nil {
		b.status = err.Error()
		return
	}
	if _, err := linkIntoProject(it.e.LibraryPath, b.cwd, p, ""); err != nil {
		b.status = err.Error()
		return
	}
	refreshIndex()
	it.e.UsedIn = append(it.e.UsedIn, filepath.Join(b.cwd, p.DirName()))
	b.buildProjects()
	b.status = "attached to " + filepath.Base(b.cwd)
}

func (b *browser) paperFor(it *item) (*paper.Paper, error) {
	b.mu.RLock()
	p := it.p
	b.mu.RUnlock()
	if p != nil {
		return p, nil
	}
	return paper.LoadInfo(it.e.LibraryPath)
}

func (b *browser) doCopy(what string) {
	it := b.current()
	if it == nil {
		return
	}
	p, err := b.paperFor(it)
	if err != nil {
		b.status = err.Error()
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

// doDelete removes the inbox copy. Project copies survive: a hardlink keeps
// the bytes alive as long as any name points at them.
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
	b.buildProjects()
	b.refilter()
	b.status = "forgotten from the inbox"
}

// printPlain is the fallback when either end is redirected, so the command
// still works in a pipe.
func (b *browser) printPlain() error {
	for _, i := range b.shown {
		e := b.all[i].e
		fmt.Println(e.Title)
		if e.Authors != "" {
			fmt.Println("  " + e.Authors)
		}
	}
	return nil
}
