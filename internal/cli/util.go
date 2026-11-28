package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/term"
)

// errSilent means the command already explained itself to the user.
var errSilent = errors.New("")

var quiet bool

func infof(format string, args ...any) {
	if quiet {
		return
	}
	fmt.Fprintf(os.Stderr, "  %s %s\n", dim(gDot()), dim(fmt.Sprintf(format, args...)))
}

func warnf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "%s %s\n", warn(gWarn()), secondary(fmt.Sprintf(format, args...)))
}

func logWriter() io.Writer {
	if quiet {
		return nil
	}
	return prefixWriter{os.Stderr}
}

type prefixWriter struct{ w io.Writer }

func (p prefixWriter) Write(b []byte) (int, error) {
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		fmt.Fprintf(p.w, "  %s %s\n", dim(gDot()), dim(line))
	}
	return len(b), nil
}

func splitTags(s string) []string {
	var out []string
	for _, t := range strings.Split(s, ",") {
		if t = normalizeTag(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// normalizeTag keeps the tag vocabulary from fragmenting into "CV",
// "computer vision" and "Computer-Vision".
func normalizeTag(t string) string {
	t = strings.ToLower(strings.TrimSpace(t))
	t = strings.TrimPrefix(t, "#")
	t = strings.Join(strings.Fields(t), "-")
	return t
}

func mergeTags(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range append(append([]string{}, a...), b...) {
		t = normalizeTag(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func appendUnique(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

func readFileOr(path, fallback string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return fallback
	}
	return string(b)
}

func existing(path string) string {
	if _, err := os.Stat(path); err == nil {
		return path
	}
	return ""
}

// stripGeneratedHeader removes the banner Write adds, so copying a file between
// directories does not stack banners.
func stripGeneratedHeader(s string) string {
	const marker = "*Extracted text. Regenerable; edit notes.md instead.*"
	if i := strings.Index(s, marker); i >= 0 {
		return strings.TrimLeft(s[i+len(marker):], "\n")
	}
	return s
}

func relativeTo(base, path string) string {
	if rel, err := filepath.Rel(base, path); err == nil && !strings.HasPrefix(rel, "..") {
		return "./" + rel
	}
	return path
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// asErr is errors.As with a friendlier name at the call site.
func asErr(err error, target any) bool { return errors.As(err, target) }

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

// interactive reports whether we can prompt: both ends must be a terminal, or
// a script would hang waiting for an answer nobody can give.
func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// plural renders a count with its noun, because "(1 papers)" reads as a bug
// even when it is not.
func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
