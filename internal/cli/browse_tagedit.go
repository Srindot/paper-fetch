package cli

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/srindot/paper-fetch/internal/paper"
)

// The tag editor: t on a paper. Tags already on it are shown as chips; what
// you type is completed from the tags you already use, most used first, so
// the same idea does not end up spelled three ways.
//
//	tab      take the highlighted suggestion
//	⏎        add what you typed; on an empty line, save
//	⌫        on an empty line, drop the last tag
//	↑ ↓      choose a suggestion
//	esc      leave without saving
//
// With papers marked, the tags you pick are added to every one of them and
// nothing is removed.
type tagEditor struct {
	its    []*item
	adding bool // several papers: add only
	chosen []string
	input  string
	sel    int
}

func (b *browser) openTagEditor() {
	its := b.targets()
	if len(its) == 0 {
		return
	}
	te := &tagEditor{its: its, adding: len(its) > 1}
	if !te.adding {
		te.chosen = append([]string{}, its[0].e.Tags...)
	}
	b.tagEdit = te
}

// suggestions are existing tags matching the word being typed, not yet
// chosen: prefix matches first, then matches anywhere, each by how often the
// tag is used.
func (b *browser) suggestions(te *tagEditor) []string {
	q := strings.ToLower(strings.TrimSpace(te.input))
	have := map[string]bool{}
	for _, t := range te.chosen {
		have[strings.ToLower(t)] = true
	}
	type scored struct {
		name  string
		rank  int
		count int
	}
	var out []scored
	for _, t := range b.tags {
		low := strings.ToLower(t.name)
		if have[low] {
			continue
		}
		switch {
		case q == "":
			out = append(out, scored{t.name, 1, t.count})
		case strings.HasPrefix(low, q):
			out = append(out, scored{t.name, 0, t.count})
		case strings.Contains(low, q):
			out = append(out, scored{t.name, 1, t.count})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].rank != out[j].rank {
			return out[i].rank < out[j].rank
		}
		return out[i].count > out[j].count
	})
	names := make([]string, 0, len(out))
	for _, s := range out {
		names = append(names, s.name)
	}
	return names
}

func (te *tagEditor) add(t string) {
	t = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t), "#"))
	if t == "" {
		return
	}
	for _, c := range te.chosen {
		if strings.EqualFold(c, t) {
			return
		}
	}
	te.chosen = append(te.chosen, t)
}

func (b *browser) tagKey(in []byte) int {
	te := b.tagEdit
	sugg := b.suggestions(te)
	if te.sel < 0 || te.sel >= len(sugg) {
		te.sel = max(0, len(sugg)-1)
	}

	// Arrow keys arrive as escape sequences.
	if in[0] == 0x1b {
		if len(in) >= 3 && in[1] == '[' {
			switch in[2] {
			case 'A':
				te.sel = max(0, te.sel-1)
			case 'B':
				te.sel = max(0, min(len(sugg)-1, te.sel+1))
			}
			return 3
		}
		b.tagEdit = nil
		b.say("tags unchanged")
		return 1
	}

	switch in[0] {
	case 9: // tab
		if len(sugg) > 0 {
			te.add(sugg[te.sel])
			te.input, te.sel = "", 0
		}
	case 13, 10:
		if strings.TrimSpace(te.input) != "" {
			te.add(te.input)
			te.input, te.sel = "", 0
			return 1
		}
		b.saveTags(te)
	case ',':
		te.add(te.input)
		te.input, te.sel = "", 0
	case 127, 8:
		if te.input != "" {
			r := []rune(te.input)
			te.input = string(r[:len(r)-1])
		} else if len(te.chosen) > 0 {
			te.chosen = te.chosen[:len(te.chosen)-1]
		}
		te.sel = 0
	case 14: // ctrl-n
		te.sel = max(0, min(len(sugg)-1, te.sel+1))
	case 16: // ctrl-p
		te.sel = max(0, te.sel-1)
	case 21: // ctrl-u
		te.input = ""
	case 3:
		b.quit = true
	default:
		if in[0] >= 32 {
			r, size := utf8.DecodeRune(in)
			if r != utf8.RuneError || size > 1 {
				te.input += string(r)
				te.sel = 0
				return size
			}
		}
	}
	return 1
}

func (b *browser) saveTags(te *tagEditor) {
	b.tagEdit = nil
	for _, it := range te.its {
		tags := te.chosen
		if te.adding {
			current := it.e.Tags
			if p, err := paper.LoadInfo(it.e.LibraryPath); err == nil {
				current = p.Tags // the file wins over the index: it may be edited by hand
			}
			tags = append(append([]string{}, current...), te.chosen...)
			tags = dedupeFold(tags)
		}
		if err := paper.SetTags(it.e.LibraryPath, tags); err != nil {
			b.failed(err.Error())
			return
		}
		it.e.Tags = append([]string{}, tags...)
		it.meta = lowerMeta(it.e)
		b.forgetPaper(it)
	}
	refreshIndex()
	b.buildTags()
	switch {
	case te.adding && len(te.chosen) == 0:
		b.say("no tags added")
	case te.adding:
		b.say("#" + strings.Join(te.chosen, " #") + b.forHowMany(te.its))
	case len(te.chosen) == 0:
		b.say("tags cleared")
	default:
		b.say("#" + strings.Join(te.chosen, " #"))
	}
}

func dedupeFold(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range in {
		k := strings.ToLower(t)
		if t == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, t)
	}
	return out
}

// drawTagEditor is a floating panel: the chips, the line being typed with the
// best completion ghosted after it, and the suggestions below.
func (b *browser) drawTagEditor(c *canvas) {
	te := b.tagEdit
	sugg := b.suggestions(te)
	const shown = 7
	// A capture arriving while the editor is open can change the tags, and
	// with them the suggestions under te.sel.
	if te.sel < 0 || te.sel >= len(sugg) {
		te.sel = max(0, len(sugg)-1)
	}

	w := min(72, c.w-4)
	h := 10 + min(shown, max(1, len(sugg)))
	x0, y0 := (c.w-w)/2, max(1, (c.h-h)/2)
	title := " tags "
	if te.adding {
		title = fmt.Sprintf(" add tags · %d papers ", len(te.its))
	}
	b.panel(c, x0, y0, w, h, title)

	bg := surfaceC
	st := func(fg hue, bold bool) style { return style{fg: fg, bg: bg, hasFg: true, hasBg: true, bold: bold} }
	left, limit := x0+3, x0+w-2

	if !te.adding {
		c.put(left, y0+1, clipText(te.its[0].e.Title, w-6), st(muted, false), limit)
	}

	// Chips, wrapping onto a second line, then the input.
	y, x := y0+3, left
	for _, t := range te.chosen {
		chip := " #" + t + " "
		if x+textWidth(chip) > limit-12 && x > left {
			y, x = y+1, left
			if y > y0+4 {
				break
			}
		}
		x = c.put(x, y, chip, style{fg: tagHue(t), bg: overlay, hasFg: true, hasBg: true}, limit)
		x++
	}
	if len(te.chosen) == 0 {
		x = c.put(x, y, "no tags yet", st(muted, false), limit)
		x += 2
	}
	if x > limit-14 {
		y, x = y+1, left
	}
	x = c.put(x, y, "#", st(gold, true), limit)
	x = c.put(x, y, te.input, st(text, true), limit)
	// The completion tab would take, ghosted after the cursor.
	ghost := ""
	if len(sugg) > 0 && te.input != "" && strings.HasPrefix(strings.ToLower(sugg[te.sel]), strings.ToLower(te.input)) {
		ghost = string([]rune(sugg[te.sel])[utf8.RuneCountInString(te.input):])
	}
	// The cursor sits on the first ghosted letter, so the completion reads
	// as one word with what you typed.
	gr := []rune(ghost)
	first, rest := " ", ""
	if len(gr) > 0 {
		first, rest = string(gr[0]), string(gr[1:])
	}
	x = c.put(x, y, first, style{fg: baseC, bg: rose, hasFg: true, hasBg: true}, limit)
	c.put(x, y, rest, st(muted, false), limit)

	// Suggestions.
	sy := y0 + 6
	c.put(left, sy, "existing tags", st(subtle, true), limit)
	if len(sugg) == 0 {
		hint := "none match — ⏎ adds it as a new tag"
		if te.input == "" {
			hint = "no other tags in the library yet"
		}
		c.put(left, sy+1, hint, st(muted, false), limit)
	}
	start := 0
	if te.sel >= shown {
		start = te.sel - shown + 1
	}
	counts := map[string]int{}
	for _, t := range b.tags {
		counts[t.name] = t.count
	}
	for i := start; i < len(sugg) && i < start+shown; i++ {
		ry := sy + 1 + i - start
		n := fmt.Sprint(counts[sugg[i]])
		if i == te.sel {
			c.fill(left-1, ry, w-4, style{bg: highlight, hasBg: true})
			c.put(left, ry, "#"+clipText(sugg[i], w-14), style{fg: rose, bg: highlight, hasFg: true, hasBg: true, bold: true}, limit)
			c.put(limit-textWidth(n)-1, ry, n, style{fg: subtle, bg: highlight, hasFg: true, hasBg: true}, limit)
			continue
		}
		c.put(left, ry, "#"+clipText(sugg[i], w-14), st(tagHue(sugg[i]), false), limit)
		c.put(limit-textWidth(n)-1, ry, n, st(muted, false), limit)
	}

	c.put(left, y0+h-2, clipText("tab complete · ↑↓ choose · ⏎ add · ⏎⏎ save · ⌫ remove · esc", w-6),
		st(muted, false), limit)
}
