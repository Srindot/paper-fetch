package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
)

// choice is one line in the picker: either a pending capture or something
// already in the library.
//
// Both appear in the same list on purpose. Filing a paper you already own into
// a new project is the same gesture as filing a new one, and it should not
// require a different command or a re-download.
type choice struct {
	capture *library.Capture
	entry   *index.Entry
}

func (c choice) title() string {
	if c.capture != nil {
		return c.capture.Title()
	}
	return c.entry.Title
}

func (c choice) subtitle() string {
	if c.capture != nil {
		return c.capture.Subtitle()
	}
	parts := []string{}
	if c.entry.Authors != "" {
		parts = append(parts, c.entry.Authors)
	}
	if c.entry.Year > 0 {
		parts = append(parts, fmt.Sprint(c.entry.Year))
	}
	if len(c.entry.Tags) > 0 {
		parts = append(parts, "#"+strings.Join(c.entry.Tags, " #"))
	}
	return strings.Join(parts, " · ")
}

func (c choice) badge() string {
	if c.capture != nil {
		return warn("inbox")
	}
	return dim("library")
}

// addInteractive shows pending captures first, then the library, and files
// whatever is chosen into the current directory.
func addInteractive(captures []library.Capture, opts addOptions) error {
	var choices []choice
	for i := range captures {
		choices = append(choices, choice{capture: &captures[i]})
	}

	ix, err := index.Load()
	if err != nil {
		return err
	}
	for _, e := range ix.All() {
		e := e
		choices = append(choices, choice{entry: &e})
	}

	if len(choices) == 0 {
		fmt.Println(secondary("Nothing to file."))
		fmt.Printf("%s\n", dim("The inbox is empty and the library has no papers yet."))
		fmt.Printf("%s\n", dim("Add one directly:  fetchpaper add <url>"))
		return nil
	}

	// A real picker when there is a terminal to draw on; the plain numbered
	// list otherwise, so the command stays usable from a script.
	pick := prompt
	if interactive() {
		pick = runPicker
	}
	picked, err := pick(choices, opts.dest)
	if err != nil {
		return err
	}
	if len(picked) == 0 {
		return nil
	}

	for i, c := range picked {
		if i > 0 {
			fmt.Println()
		}
		var err error
		if c.capture != nil {
			err = addOne(*c.capture, opts)
		} else {
			err = fileFromLibrary(*c.entry, opts)
		}
		if errors.Is(err, errSkipped) {
			infof("skipped %s", truncate(c.title(), 50))
		} else if err != nil {
			warnf("%s: %v", truncate(c.title(), 50), err)
		}
	}
	return nil
}

// prompt draws the list and reads a selection.
//
// It is deliberately the simplest thing that works: a numbered list and a line
// of input. A fuzzy finder belongs here eventually, but it is a thin layer over
// "show these, return a selection", and getting that interface right matters
// more than how it is drawn.
func prompt(choices []choice, dest string) ([]choice, error) {
	fmt.Printf("%s %s\n\n", dim("filing into"), accent(shortenPath(dest)))

	for i, c := range choices {
		fmt.Printf("%s %s  %s\n", dim(fmt.Sprintf("%3d", i+1)), bold(truncate(c.title(), 66)), c.badge())
		if sub := c.subtitle(); sub != "" {
			fmt.Printf("    %s\n", renderSubtitle(truncate(sub, 72)))
		}
	}

	fmt.Printf("\n%s %s ", accent(gBullet()), dim("numbers, ranges, or q:"))
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		fmt.Println()
		return nil, nil
	}
	line = strings.TrimSpace(line)
	if line == "" || strings.EqualFold(line, "q") {
		return nil, nil
	}

	idx, err := parseSelection(line, len(choices))
	if err != nil {
		return nil, err
	}
	out := make([]choice, 0, len(idx))
	for _, i := range idx {
		out = append(out, choices[i])
	}
	fmt.Println()
	return out, nil
}

// parseSelection accepts "3", "1,4,7", "2-5" and combinations, because filing
// tends to happen in batches rather than one at a time.
func parseSelection(s string, max int) ([]int, error) {
	seen := map[int]bool{}
	var out []int

	for _, field := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		if field == "" {
			continue
		}
		lo, hi := field, field
		if i := strings.Index(field, "-"); i > 0 {
			lo, hi = field[:i], field[i+1:]
		}
		a, err1 := strconv.Atoi(strings.TrimSpace(lo))
		b, err2 := strconv.Atoi(strings.TrimSpace(hi))
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("could not read %q as a selection", field)
		}
		if a > b {
			a, b = b, a
		}
		for n := a; n <= b; n++ {
			if n < 1 || n > max {
				return nil, fmt.Errorf("%d is not in the list", n)
			}
			if !seen[n] {
				seen[n] = true
				out = append(out, n-1)
			}
		}
	}
	return out, nil
}
