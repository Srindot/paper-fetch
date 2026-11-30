package cli

import (
	"fmt"
	"hash/fnv"
	"os"
	"strings"
	"sync/atomic"
)

// Rosé Pine. https://rosepinetheme.com
//
// Terminals vary in what they support, so each colour carries both a 24-bit
// value and the nearest xterm-256 index. Truecolor is used where the terminal
// advertises it and the 256-colour approximation elsewhere, which keeps the
// palette recognisable on a plain TERM=xterm-256color session.
type hue struct {
	r, g, b uint8
	x256    uint8
}

var (
	love   = hue{0xeb, 0x6f, 0x92, 211} // errors, destructive things
	gold   = hue{0xf6, 0xc1, 0x77, 222} // warnings, years
	rose   = hue{0xeb, 0xbc, 0xba, 181} // highlights
	pine   = hue{0x31, 0x74, 0x8f, 31}  // paths, structural detail
	foam   = hue{0x9c, 0xcf, 0xd8, 152} // success, the library badge
	iris   = hue{0xc4, 0xa7, 0xe7, 183} // tags
	text   = hue{0xe0, 0xde, 0xf4, 189} // primary text
	subtle = hue{0x90, 0x8c, 0xaa, 103} // secondary text
	muted  = hue{0x6e, 0x6a, 0x86, 60}  // tertiary text, separators

	// Surfaces. These are the only colours ever painted as a background, and
	// only on the row under the cursor — a selection bar reads instantly where
	// a coloured glyph does not. Everything else stays transparent, so the
	// terminal's own background still shows through.
	overlay   = hue{0x26, 0x23, 0x3a, 235} // the inactive column's cursor
	highlight = hue{0x40, 0x3d, 0x52, 238} // the active column's cursor
)

// colourMode is resolved once, from the environment.
//
// FETCHPAPER_COLOR overrides detection; NO_COLOR disables colour entirely, as
// the convention at no-color.org requires; and output that is not a terminal is
// left plain so that piping to another tool stays parseable.
var colourMode = detectColour()

type mode int

const (
	modeNone mode = iota
	mode256
	modeTrue
)

func detectColour() mode {
	switch strings.ToLower(os.Getenv("FETCHPAPER_COLOR")) {
	case "never", "no", "0":
		return modeNone
	case "always":
		if supportsTruecolor() {
			return modeTrue
		}
		return mode256
	}

	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return modeNone
	}
	fi, err := os.Stdout.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return modeNone
	}
	if supportsTruecolor() {
		return modeTrue
	}
	return mode256
}

func supportsTruecolor() bool {
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	return ct == "truecolor" || ct == "24bit"
}

func (h hue) paint(s string) string {
	switch colourMode {
	case modeTrue:
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", h.r, h.g, h.b, s)
	case mode256:
		return fmt.Sprintf("\x1b[38;5;%dm%s\x1b[0m", h.x256, s)
	}
	return s
}

func (h hue) bold(s string) string {
	switch colourMode {
	case modeTrue:
		return fmt.Sprintf("\x1b[1;38;2;%d;%d;%dm%s\x1b[0m", h.r, h.g, h.b, s)
	case mode256:
		return fmt.Sprintf("\x1b[1;38;5;%dm%s\x1b[0m", h.x256, s)
	}
	return s
}

// Semantic helpers. Call sites name the meaning, not the colour, so the palette
// can be changed in one place.

func bold(s string) string      { return text.bold(s) }
func dim(s string) string       { return muted.paint(s) }
func secondary(s string) string { return subtle.paint(s) }
func ok(s string) string        { return foam.bold(s) }
func warn(s string) string      { return gold.paint(s) }
func bad(s string) string       { return love.paint(s) }
func tagged(s string) string    { return iris.paint(s) }
func path(s string) string      { return pine.paint(s) }
func year(s string) string      { return gold.paint(s) }
func accent(s string) string    { return rose.paint(s) }

// Glyphs degrade to ASCII when the locale is not UTF-8, so output stays
// readable over a plain ssh session.
var unicodeOK = isUTF8()

func isUTF8() bool {
	for _, v := range []string{os.Getenv("LC_ALL"), os.Getenv("LC_CTYPE"), os.Getenv("LANG")} {
		if strings.Contains(strings.ToUpper(v), "UTF-8") || strings.Contains(strings.ToUpper(v), "UTF8") {
			return true
		}
	}
	return false
}

func glyph(fancy, plain string) string {
	if unicodeOK {
		return fancy
	}
	return plain
}

var (
	gCheck  = func() string { return glyph("✓", "+") }
	gDot    = func() string { return glyph("·", "-") }
	gArrow  = func() string { return glyph("→", "->") }
	gBullet = func() string { return glyph("▸", ">") }
	gWarn   = func() string { return glyph("!", "!") }
)

// tagPalette is Rosé Pine's accents, one of which each tag wears.
var tagPalette = []hue{iris, foam, rose, gold, love, pine}

// tagHue gives a tag its own colour, the same in the list, the pills, the
// editor and the digest. Each tag starts from the colour its name hashes to;
// assignTagHues then moves tags off colours already taken, most used first,
// so a handful of tags are all told apart and the common ones keep theirs.
func tagHue(tag string) hue {
	tag = strings.ToLower(strings.TrimPrefix(tag, "#"))
	if m := tagHues.Load(); m != nil {
		if h, ok := (*m)[tag]; ok {
			return h
		}
	}
	return tagPalette[tagSlot(tag)]
}

func tagSlot(tag string) int {
	h := fnv.New32a()
	h.Write([]byte(tag))
	return int(h.Sum32() % uint32(len(tagPalette)))
}

var tagHues atomic.Pointer[map[string]hue]

// assignTagHues colours the library's tags, given most used first. Once
// every colour is taken, the next tags share again, starting afresh.
func assignTagHues(tags []string) {
	m := map[string]hue{}
	taken := make([]bool, len(tagPalette))
	used := 0
	for _, t := range tags {
		t = strings.ToLower(t)
		if _, ok := m[t]; ok {
			continue
		}
		if used == len(tagPalette) {
			taken, used = make([]bool, len(tagPalette)), 0
		}
		i := tagSlot(t)
		for taken[i] {
			i = (i + 1) % len(tagPalette)
		}
		taken[i] = true
		used++
		m[t] = tagPalette[i]
	}
	tagHues.Store(&m)
}
