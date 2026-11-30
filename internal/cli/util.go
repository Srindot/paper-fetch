package cli

import (
	"errors"
	"fmt"
	"os"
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

func readFileOr(path, fallback string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return fallback
	}
	return string(b)
}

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
	if strings.HasSuffix(noun, "y") && !strings.ContainsAny(noun[len(noun)-2:len(noun)-1], "aeiou") {
		return fmt.Sprintf("%d %sies", n, noun[:len(noun)-1]) // entry, entries
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
