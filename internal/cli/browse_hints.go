package cli

import "fmt"

// The key bar: one line above the status bar naming what you can do right
// now. A feature nobody remembers is a feature nobody uses, so the keys for
// the current situation are always on screen — in a list, inside a paper's
// fields, in the citation tree, while typing a search or editing tags. The
// most useful come first; what does not fit is behind ?.
//
// Each hint is clickable: a click sends its key.

type hint struct {
	key   string // as shown
	label string
	send  []byte // what a click sends; nil when it is not one keypress
}

func k(key, label string, send ...byte) hint { return hint{key, label, send} }

// hintsShown is whether the terminal is tall enough to spare the row.
func (b *browser) hintsShown() bool { return b.h >= 12 }

func (b *browser) hints() []hint {
	switch {
	case b.help:
		return []hint{k("any key", "close the help")}
	case b.tagEdit != nil:
		return []hint{k("tab", "complete", 9), k("↑↓", "choose"), k("⏎", "add · ⏎ again saves", 13),
			k(",", "next tag", ','), k("⌫", "remove last", 127), k("esc", "cancel", 0x1b)}
	case b.menu != "":
		return []hint{k("letter", "pick from the menu"), k("esc", "cancel", 0x1b)}
	case b.confirm != "":
		return []hint{k("y", "yes", 'y'), k("n", "no", 'n')}
	case b.typing && !b.listingPapers():
		return []hint{k("type", "to filter this list"), k("⏎", "done", 13), k("esc", "stop typing", 0x1b), k("ctrl-w", "delete word", 23)}
	case b.typing:
		return []hint{k("type", "to filter"), k("⏎", "done", 13), k("esc", "stop typing", 0x1b), k("ctrl-w", "delete word", 23),
			k("a: j: t: kw:", "author journal tag keyword"), k("y: rt: is: has:", "year rating state present")}
	case b.loc == paneFind && b.find != nil && b.find.typing:
		return []hint{k("type", "papers · authors · tags · keywords · projects"), k("↑↓", "choose"), k("⏎", "go", 13),
			k("ctrl-w", "delete word", 23), k("esc", "browse results", 0x1b)}
	case b.searching():
		return []hint{k("type", "a topic or a researcher's name"), k("⏎", "search", 13), k("ctrl-w", "delete word", 23),
			k("esc", "cancel", 0x1b)}
	case b.cites != nil && b.cites.search != nil && b.onAuthorRow():
		return []hint{k("j k", "move"), k("l", "their papers", 'l'), k("y", "copy name", 'y'),
			k("u", "copy profile link", 'u'), k("o", "open profile", 'o'), k("W", "Google Scholar", 'W'),
			k("tab", "papers ⇄ researchers", 9), k("/", "new search", '/'), k("esc", "close", 0x1b)}
	case b.cites != nil && b.cites.search != nil:
		return []hint{k("j k", "move"), k("l", "unfold references", 'l'), k("y", "copy title — authors", 'y'),
			k("u", "copy link", 'u'), k("⏎", "open · go to yours", 13), k("W", "Google Scholar", 'W'),
			k("tab", "papers ⇄ researchers", 9), k("/", "new search", '/'), k("esc", "close", 0x1b)}
	case b.cites != nil && b.onAuthorRow():
		return []hint{k("j k", "move"), k("l", "their papers", 'l'), k("h", "fold / up", 'h'),
			k("y", "copy name", 'y'), k("u", "copy profile link", 'u'), k("o", "open profile", 'o'),
			k("W", "Google Scholar", 'W'), k("tab", "references · cited by · authors", 9), k("esc", "close", 0x1b)}
	case b.cites != nil:
		return []hint{k("j k", "move"), k("l", "unfold", 'l'), k("h", "fold / up", 'h'),
			k("y", "copy title — authors", 'y'), k("u", "copy link", 'u'), k("Y", "copy title", 'Y'),
			k("⏎", "open · go to yours", 13), k("W", "Google Scholar", 'W'),
			k("tab", "references · cited by · authors", 9), k("R", "refresh", 'R'), k("esc", "close", 0x1b)}
	case b.focus:
		return []hint{k("j k", "field"), k("y", "copy this field", 'y'), k("⏎", "open it", 13),
			k("o", "open PDF", 'o'), k("h", "back", 'h'), k("?", "all keys", '?')}
	}

	switch b.loc {
	case paneRoot:
		return []hint{k("j k", "move"), k("l", "open", 'l'), k("gl gp gt", "library · projects · tags"),
			k("s", "search", 's'), k("/", "filter", '/'), k("?", "all keys", '?'), k("q", "quit", 'q')}
	case paneProjects:
		return []hint{k("j k", "move"), k("l", "open project", 'l'), k("/", "filter", '/'), k("h", "back", 'h'),
			k("gl gt", "library · tags"), k("?", "all keys", '?')}
	case paneTags:
		return []hint{k("j k", "move"), k("l", "papers with this tag", 'l'), k("/", "filter", '/'), k("h", "back", 'h'),
			k("gl gp", "library · projects"), k("?", "all keys", '?')}
	case paneFind:
		return []hint{k("j k", "move"), k("⏎", "go there", 13), k("/", "type again", '/'), k("o", "open PDF", 'o'),
			k("y", "copy…", 'y'), k("S", "search online", 'S'), k("h", "back", 'h'), k("?", "all keys", '?')}
	case paneDigest:
		only := k("f", "only this topic", 'f')
		seen := k("a", "include seen", 'a')
		b.mu.RLock()
		if dv := b.digest; dv != nil {
			if dv.filter != "" {
				only = k("f", "every topic", 'f')
			}
			if dv.all {
				seen = k("a", "only new", 'a')
			}
		}
		b.mu.RUnlock()
		if row := b.currentDigestRow(); row != nil && row.head {
			fold := k("l", "unfold", 'l')
			if row.open {
				fold = k("l", "fold", 'l')
			}
			return []hint{k("j k", "move"), fold, only, seen, k("R", "fetch again", 'R'), k("h", "back", 'h'), k("?", "all keys", '?')}
		}
		return []hint{k("j k", "move"), k("⏎", "open on arXiv · save it there", 13), k("y", "copy title — authors", 'y'),
			k("u", "copy link", 'u'), only, seen, k("P", "open PDF", 'P'), k("W", "Google Scholar", 'W'),
			k("R", "fetch again", 'R'), k("h", "heading", 'h'), k("?", "all keys", '?')}
	}

	// A list of papers.
	if b.current() == nil {
		return []hint{k("h", "back", 'h'), k("/", "filter", '/'), k("s", "search", 's'), k("gl gp gt", "library · projects · tags"), k("?", "all keys", '?')}
	}
	if n := len(b.marks); n > 0 {
		return []hint{k("space", "mark / unmark", ' '), k("y", fmt.Sprintf("copy %d", n), 'y'),
			k("t", fmt.Sprintf("tag %d", n), 't'), k("a", fmt.Sprintf("attach %d here", n), 'a'),
			k("r", "reading status", 'r'), k("1–5", "rate"), k("esc", "unmark all", 0x1b)}
	}
	hs := []hint{k("o", "open in Okular", 'o'), k("l", "details", 'l'), k("y", "copy…", 'y'),
		k("t", "tags", 't'), k("c", "citation tree", 'c'), k("w", "authors' papers", 'w'), k("S", "search everything", 'S'), k("r", "read status", 'r'), k("1–5", "rate")}
	if b.loc == paneProject {
		hs = append(hs, k("d", "remove from project", 'd'))
	} else {
		hs = append(hs, k("a", "attach here", 'a'))
	}
	return append(hs, k("space", "mark", ' '), k("/", "filter", '/'), k("s", "search", 's'), k("n", "notes", 'n'),
		k("O", "open…", 'O'), k("?", "all keys", '?'))
}

// drawHints lays the hints out on one row, dropping from the end what does
// not fit but always keeping "?" when it is there.
func (b *browser) drawHints(c *canvas, y int) {
	hs := b.hints()
	width := func(h hint) int { return textWidth(h.key) + 1 + textWidth(h.label) + 3 }

	var help *hint
	if last := hs[len(hs)-1]; last.key == "?" {
		help = &last
		hs = hs[:len(hs)-1]
	}
	room := c.w - 2
	if help != nil {
		room -= width(*help)
	}
	var fit []hint
	used := 0
	for _, h := range hs {
		if used+width(h) > room {
			break
		}
		fit = append(fit, h)
		used += width(h)
	}
	if help != nil {
		fit = append(fit, *help)
	}

	x := 1
	for _, h := range fit {
		x0 := x
		x = c.put(x, y, h.key, fgb(gold), c.w)
		x = c.put(x+1, y, h.label, fgs(subtle), c.w)
		if h.send != nil {
			b.hits = append(b.hits, hit{x0, x, y, "hint", len(b.hintKeys)})
			b.hintKeys = append(b.hintKeys, h.send)
		}
		x += 3
	}
}

// onAuthorRow reports whether the citation pane's cursor is on an author.
func (b *browser) onAuthorRow() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	cv := b.cites
	if cv == nil {
		return false
	}
	rows := cv.rows()
	i := cv.cur[cv.tab]
	return i >= 0 && i < len(rows) && rows[i].n != nil && rows[i].n.author != nil
}

// searching reports whether a search query is being typed.
func (b *browser) searching() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.cites != nil && b.cites.search != nil && b.cites.search.editing
}
