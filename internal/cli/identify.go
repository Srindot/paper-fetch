package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/srindot/paper-fetch/internal/extract"
	"github.com/srindot/paper-fetch/internal/paper"
	"github.com/srindot/paper-fetch/internal/resolve"
)

// errSkipped means the user chose not to file this document.
var errSkipped = errors.New("skipped")

// needsIdentifying reports whether a record is too poor to file silently.
//
// A paper filed under a guessed title is worse than one not filed at all. The
// directory name, the citation key and the .bib entry are all derived from the
// title, so a wrong title is wrong everywhere and stays wrong: nothing
// re-derives those names later. Asking once, at the only moment the user still
// remembers what they were looking at, costs a second and saves that.
func needsIdentifying(p *paper.Paper, confidence paper.Confidence) bool {
	t := strings.TrimSpace(p.Title)
	return confidence == paper.Low || t == "" || t == "Untitled"
}

// identify asks the user what a document actually is.
//
// It returns errSkipped if they decline to file it. When there is no terminal
// the record is left as guessed, with a warning, so that scripts never block.
func identify(p *paper.Paper, pdfPath, sourceURL string) error {
	if !interactive() {
		warnf("filing %q with guessed metadata — press e on it in 'fetchpaper' to correct it", truncate(p.Title, 48))
		return nil
	}

	fmt.Printf("\n%s %s\n", warn(gWarn()), bold("This document could not be identified."))
	if t := strings.TrimSpace(p.Title); t != "" && t != "Untitled" {
		fmt.Printf("  %s %s\n", dim("guess   "), secondary(truncate(t, 66)))
	}
	if sourceURL != "" {
		fmt.Printf("  %s %s\n", dim("from    "), path(truncate(sourceURL, 66)))
	}
	// The opening prose identifies a document far better than a guessed title,
	// and saves opening the PDF just to find out what it is.
	if snip := opening(pdfPath); snip != "" {
		fmt.Printf("  %s %s\n", dim("begins  "), secondary(snip))
	}

	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Printf("\n%s\n", dim("Type the correct title, or: [enter] keep the guess  [s] skip  [o] open the PDF"))
		fmt.Printf("%s ", accent(gBullet()))

		line, err := reader.ReadString('\n')
		if err != nil {
			fmt.Println()
			return nil // EOF: keep what we have rather than lose the download
		}
		answer := strings.TrimSpace(line)

		switch {
		case answer == "":
			return nil
		case strings.EqualFold(answer, "s"):
			return errSkipped
		case strings.EqualFold(answer, "o"):
			if pdfPath == "" {
				warnf("there is no document to open")
				continue
			}
			if err := openExternal(pdfPath); err != nil {
				warnf("could not open it: %v", err)
			}
			continue
		}

		applyTitle(p, answer)
		return nil
	}
}

// applyTitle takes the title the user typed and tries to turn it into a real
// record, because a correct title is itself a lookup key.
func applyTitle(p *paper.Paper, title string) {
	p.Title = title

	match, score, err := resolve.CrossrefSearch(title)
	if err != nil || score < 70 || !titlesAgree(match.Title, title) {
		infof("filed under the title you gave; no catalogue match")
		return
	}

	fmt.Printf("  %s %s\n", ok(gCheck()), secondary("matched "+truncate(match.Title, 56)))
	// Keep the identifiers and prose the match supplies, but never discard
	// what the user typed in favour of a merely similar title.
	p.Title = match.Title
	if len(p.Authors) == 0 {
		p.Authors = match.Authors
	}
	if p.Year == 0 {
		p.Year = match.Year
	}
	if p.DOI == "" {
		p.DOI = match.DOI
	}
	if p.Abstract == "" {
		p.Abstract = match.Abstract
	}
	if p.Journal == "" {
		p.Journal = match.Journal
	}
	if p.Type == "" || p.Type == paper.TypeUnknown {
		p.Type = match.Type
	}
}

// titlesAgree guards against Crossref returning a confident match for a title
// that merely shares vocabulary with what was typed.
func titlesAgree(a, b string) bool {
	fields := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, w := range strings.Fields(strings.ToLower(paper.Asciify(s))) {
			if len(w) > 3 {
				out[w] = true
			}
		}
		return out
	}
	fa, fb := fields(a), fields(b)
	if len(fb) == 0 {
		return false
	}
	hit := 0
	for w := range fb {
		if fa[w] {
			hit++
		}
	}
	return hit*2 >= len(fb) // at least half the words the user typed
}

// opening returns the first readable prose of a document, collapsed to a line.
func opening(pdfPath string) string {
	if pdfPath == "" {
		return ""
	}
	text, err := extract.FirstPage(pdfPath)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(extract.Reflow(text), "\n") {
		line = strings.TrimSpace(line)
		// Skip furniture and OCR noise; a real sentence has several words.
		if len(line) > 40 && len(strings.Fields(line)) > 6 {
			return truncate(line, 66)
		}
	}
	return ""
}
