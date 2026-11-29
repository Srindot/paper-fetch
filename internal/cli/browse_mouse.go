package cli

import (
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/srindot/paper-fetch/internal/paper"
)

// Mouse support, in SGR mode: clicks select, a click on something already
// selected goes into it, a click on a link opens it, and the wheel scrolls.
//
// While the program owns the mouse, the terminal's own click-to-select is
// off — hold shift to get it back for a moment. Copying a single field is
// usually easier the other way: l into the paper, j to the field, y.
const (
	mouseOn  = "\x1b[?1000h\x1b[?1002h\x1b[?1006h"
	mouseOff = "\x1b[?1006l\x1b[?1002l\x1b[?1000l"
)

// parseMouse reads ESC [ < b ; x ; y (M|m) and reports its length, or 0 if
// the input is not a complete mouse report.
func parseMouse(in []byte) (btn, x, y int, press bool, n int) {
	if len(in) < 6 || in[0] != 0x1b || in[1] != '[' || in[2] != '<' {
		return
	}
	end := -1
	for i := 3; i < len(in); i++ {
		if in[i] == 'M' || in[i] == 'm' {
			end = i
			break
		}
	}
	if end < 0 {
		return
	}
	parts := strings.Split(string(in[3:end]), ";")
	if len(parts) != 3 {
		return 0, 0, 0, false, end + 1
	}
	btn, _ = strconv.Atoi(parts[0])
	x, _ = strconv.Atoi(parts[1])
	y, _ = strconv.Atoi(parts[2])
	return btn, x - 1, y - 1, in[end] == 'M', end + 1
}

func (b *browser) mouse(btn, x, y int, press bool) {
	if !press {
		return
	}
	switch btn {
	case 64: // wheel up
		b.scrollBy(-3)
		return
	case 65: // wheel down
		b.scrollBy(3)
		return
	}
	if btn != 0 {
		return
	}
	if b.help || b.menu != "" || b.confirm != "" {
		b.help, b.menu = false, ""
		return
	}

	if b.frame != nil {
		if link := b.frame.linkAt(x, y); link != "" {
			b.openLink(link)
			return
		}
	}
	for _, h := range b.hits {
		if y != h.y || x < h.x0 || x >= h.x1 {
			continue
		}
		b.clickHit(h)
		return
	}
}

func (b *browser) scrollBy(n int) {
	if b.focus {
		b.fieldCur += n / 3
		if b.fieldCur < 0 {
			b.fieldCur = 0
		}
		return
	}
	b.move(n)
}

// clickHit acts on what was drawn under a click. Clicking the thing already
// selected goes into it, the way a double-click would.
func (b *browser) clickHit(h hit) {
	switch h.kind {
	case "root":
		if b.loc == paneRoot && b.cursor == h.idx {
			b.enter()
			return
		}
		b.rootCur = h.idx
		b.goTo([]pane{paneLibrary, paneProjects, paneTags}[h.idx], "")
	case "row":
		if b.cursor == h.idx {
			b.enter()
			return
		}
		b.focus = false
		b.cursor = h.idx
	case "hint":
		if h.idx < len(b.hintKeys) {
			b.keys(b.hintKeys[h.idx])
		}
	case "cite":
		if cv := b.cites; cv != nil {
			if cv.cur[cv.tab] == h.idx {
				b.citeKey([]byte{13})
				return
			}
			cv.cur[cv.tab] = h.idx
		}
	case "field":
		b.focus = true
		if b.fieldCur == h.idx {
			b.openField()
			return
		}
		b.fieldCur = h.idx
	}
}

// openLink opens a hyperlink clicked in the interface: papers in the reader,
// text files in the editor, anything else with the desktop's default.
func (b *browser) openLink(link string) {
	if strings.HasPrefix(link, "file://") {
		u, err := url.Parse(link)
		if err != nil {
			b.failed(err.Error())
			return
		}
		p := u.Path
		switch {
		case strings.HasSuffix(p, ".pdf"):
			b.report(openPDF(p), "opened "+filepath.Base(filepath.Dir(p)))
		case strings.HasSuffix(p, paper.NotesFile), strings.HasSuffix(p, ".md"), strings.HasSuffix(p, ".yaml"):
			b.report(b.editFile(p), "saved")
		default:
			b.report(openExternal(p), "opened")
		}
		return
	}
	b.report(openExternal(link), "opened "+clipText(link, 50))
}

func (b *browser) report(err error, ok string) {
	if err != nil {
		b.failed(err.Error())
		return
	}
	b.say(ok)
}
