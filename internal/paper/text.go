package paper

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	spaceRe = regexp.MustCompile(`\s+`)
	andRe   = regexp.MustCompile(`(?i)\s+and\s+`)
)

func collapseSpaces(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func regexpSplitAnd(s string) []string {
	return andRe.Split(s, -1)
}

// nonDecomposing holds letters that have no canonical decomposition, so
// stripping combining marks alone would leave them unchanged.
var nonDecomposing = map[rune]string{
	'ø': "o", 'Ø': "O", 'æ': "ae", 'Æ': "AE", 'œ': "oe", 'Œ': "OE",
	'ß': "ss", 'đ': "d", 'Đ': "D", 'ð': "d", 'Ð': "D", 'þ': "th", 'Þ': "Th",
	'ł': "l", 'Ł': "L", 'ı': "i", 'ħ': "h", 'ŋ': "n", 'ẞ': "SS",
}

// Asciify transliterates text to ASCII so that names and titles survive being
// used as filenames. Accents are removed by decomposing each character and
// dropping the combining marks, which turns "Müller" into "Muller" rather than
// the "Mller" you get from deleting non-ASCII bytes.
func Asciify(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue // combining mark, e.g. the umlaut of ü
		}
		if rep, ok := nonDecomposing[r]; ok {
			b.WriteString(rep)
			continue
		}
		if r < 128 {
			b.WriteRune(r)
			continue
		}
		switch r {
		case '–', '—', '−':
			b.WriteByte('-')
		case '‘', '’':
			b.WriteByte('\'')
		case '“', '”':
			b.WriteByte('"')
		case ' ', ' ', ' ':
			b.WriteByte(' ')
		}
		// Anything still unhandled (CJK, symbols) is dropped: it cannot be
		// represented in a portable filename.
	}
	return b.String()
}

var slugDrop = regexp.MustCompile(`[^A-Za-z0-9]+`)

// Slug makes a filesystem-safe token: ASCII letters, digits and underscores,
// truncated on a word boundary so names stay readable.
func Slug(s string, max int) string {
	s = Asciify(s)
	s = slugDrop.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if max > 0 && len(s) > max {
		s = s[:max]
		if i := strings.LastIndex(s, "_"); i > max/2 {
			s = s[:i]
		}
		s = strings.Trim(s, "_")
	}
	return s
}
