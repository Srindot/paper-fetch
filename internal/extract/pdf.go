package extract

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ErrNoPdftotext is returned when the only mandatory external tool is absent.
var ErrNoPdftotext = errors.New("pdftotext not found: install poppler-utils")

// Available reports whether pdftotext can be run.
func Available() bool {
	_, err := exec.LookPath("pdftotext")
	return err == nil
}

// Raw runs pdftotext over a page range. first and last are 1-based; zero means
// "no limit".
//
// Note the absence of -layout. That flag preserves the physical arrangement of
// the page, which on a two-column paper interleaves both columns on every line.
// Without it pdftotext uses reading order, which is what prose needs. Tables
// suffer, and that is the right trade for a searchable corpus.
func Raw(path string, first, last int) (string, error) {
	if !Available() {
		return "", ErrNoPdftotext
	}
	args := []string{}
	if first > 0 {
		args = append(args, "-f", fmt.Sprint(first))
	}
	if last > 0 {
		args = append(args, "-l", fmt.Sprint(last))
	}
	args = append(args, "-enc", "UTF-8", path, "-")

	cmd := exec.Command("pdftotext", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("pdftotext: %w: %s", err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// Fulltext produces the cleaned, searchable text of a whole document.
func Fulltext(path string) (string, error) {
	raw, err := Raw(path, 0, 0)
	if err != nil {
		return "", err
	}
	return Clean(raw), nil
}

// FirstPage returns the raw text of page one, used for identifier recovery.
func FirstPage(path string) (string, error) {
	return Raw(path, 1, 2)
}

// Info returns pdfinfo's key/value output, which carries the document
// properties some publishers fill in and most LaTeX workflows do not.
func Info(path string) map[string]string {
	out := map[string]string{}
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		return out
	}
	b, err := exec.Command("pdfinfo", "-enc", "UTF-8", path).Output()
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		if i := strings.Index(line, ":"); i > 0 {
			out[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return out
}
