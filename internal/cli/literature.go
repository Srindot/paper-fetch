package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/paper"
)

// locate finds the paper a query refers to.
//
// Resolution deliberately prefers what is in front of you: the current
// directory first, then papers filed in it, then the whole library. Working on
// a chapter and typing a word from a paper's title should find that chapter's
// copy, not an unrelated one from three projects ago.
func locate(query string) (dir string, p *paper.Paper, err error) {
	cwd, _ := os.Getwd()

	if paper.IsPaperDir(cwd) {
		if query == "" {
			p, err = paper.LoadInfo(cwd)
			return cwd, p, err
		}
	}

	if query == "" {
		return "", nil, fmt.Errorf("say which paper: fetchpaper show <terms>")
	}

	if hits := matchLocal(cwd, query); len(hits) == 1 {
		p, err = paper.LoadInfo(hits[0])
		return hits[0], p, err
	} else if len(hits) > 1 {
		return "", nil, ambiguous(hits)
	}

	ix, err := index.Load()
	if err != nil {
		return "", nil, err
	}
	entries := ix.Search(query)
	switch len(entries) {
	case 0:
		return "", nil, fmt.Errorf("nothing matched %q", query)
	case 1:
		// Prefer a project copy, since that is the one carrying your notes.
		dir = entries[0].LibraryPath
		for _, u := range entries[0].UsedIn {
			if paper.IsPaperDir(u) {
				dir = u
				break
			}
		}
		p, err = paper.LoadInfo(dir)
		return dir, p, err
	}

	var titles []string
	for _, e := range entries {
		titles = append(titles, e.Title)
	}
	return "", nil, fmt.Errorf("%q matches %d papers:\n  %s", query, len(entries),
		strings.Join(titles[:min(len(titles), 8)], "\n  "))
}

// otherCopies lists every directory holding this paper, from the index.
func otherCopies(p *paper.Paper, dir string) []string {
	ix, err := index.Load()
	if err != nil {
		return nil
	}
	e, ok := ix.FindDuplicate(p)
	if !ok {
		return nil
	}
	out := append([]string{}, e.UsedIn...)
	if e.LibraryPath != "" && e.LibraryPath != dir {
		out = append(out, e.LibraryPath)
	}
	return out
}

func matchLocal(dir, query string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	terms := strings.Fields(strings.ToLower(query))
	var hits []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		full := filepath.Join(dir, e.Name())
		p, err := paper.LoadInfo(full)
		if err != nil {
			continue
		}
		hay := strings.ToLower(p.Title + " " + p.AuthorLine() + " " + strings.Join(p.Tags, " ") + " " + strings.Join(p.Keywords, " "))
		if matchesAllTerms(hay, terms) {
			hits = append(hits, full)
		}
	}
	return hits
}

func matchesAllTerms(hay string, terms []string) bool {
	for _, t := range terms {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

func ambiguous(hits []string) error {
	var names []string
	for _, h := range hits {
		names = append(names, filepath.Base(h))
	}
	return fmt.Errorf("that matches several papers here:\n  %s", strings.Join(names, "\n  "))
}

// cmdShow prints everything known about one paper.
func cmdShow(args []string) error {
	dir, p, err := locate(strings.Join(args, " "))
	if err != nil {
		return err
	}
	pr, _ := paper.LoadProvenance(dir)

	fmt.Printf("\n%s\n", bold(p.Title))
	fmt.Printf("%s", secondary(p.AuthorLine()))
	if p.Year > 0 {
		fmt.Printf("  %s", year(fmt.Sprint(p.Year)))
	}
	fmt.Println()

	if p.Journal != "" {
		fmt.Printf("%s\n", accent(p.Journal))
	}
	if len(p.Keywords) > 0 {
		fmt.Printf("%s\n", dim(strings.Join(p.Keywords, " · ")))
	}
	if len(p.Tags) > 0 {
		fmt.Printf("%s\n", tagged("#"+strings.Join(p.Tags, " #")))
	}

	fmt.Println()
	field := func(k, v string) {
		if v != "" {
			fmt.Printf("  %s %s\n", dim(fmt.Sprintf("%-9s", k)), v)
		}
	}
	field("doi", p.DOI)
	field("arxiv", p.ArxivID)
	field("url", path(p.URL))
	field("here", path(shortenPath(dir)))
	if pr != nil {
		field("metadata", secondary(string(pr.Confidence)+" ("+pr.MetadataFrom+")"))
		field("fulltext", secondary(pr.FulltextFrom))
	}

	// A project copy deliberately carries no used_in list — that belongs to the
	// canonical entry — so ask the index where else this paper is filed.
	for _, u := range otherCopies(p, dir) {
		if u == dir {
			continue
		}
		fmt.Printf("  %s %s\n", dim("also in "), path(shortenPath(u)))
	}

	if p.Abstract != "" {
		fmt.Printf("\n%s\n%s\n", dim("abstract"), wrap(p.Abstract, 76, "  "))
	}

	if n := notePreview(dir); n != "" {
		fmt.Printf("\n%s\n%s\n", dim("your notes"), n)
	}
	fmt.Println()
	return nil
}

// notePreview shows the first lines you actually wrote.
//
// The notes template surrounds your writing with a header and a copy of the
// abstract, so the preview reads only the region between the first heading and
// the horizontal rule that introduces the boilerplate. Without that bound, a
// paper you have not written a word about appears to have extensive notes.
func notePreview(dir string) string {
	body := readFileOr(filepath.Join(dir, paper.NotesFile), "")
	if body == "" {
		return ""
	}
	if i := strings.Index(body, "\n---"); i >= 0 {
		body = body[:i]
	}

	var kept []string
	started := false
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "## ") {
			started = true // past the title block, into your sections
			continue
		}
		if !started || t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		kept = append(kept, "  "+t)
		if len(kept) == 4 {
			kept = append(kept, "  "+gDot())
			break
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return secondary(strings.Join(kept, "\n"))
}

// cmdOpen opens the PDF in whatever the system uses for PDFs.
func cmdOpen(args []string) error {
	dir, p, err := locate(strings.Join(args, " "))
	if err != nil {
		return err
	}
	pdf := filepath.Join(dir, paper.PDFFile)
	if _, err := os.Stat(pdf); err != nil {
		return fmt.Errorf("no PDF stored for %q", p.Title)
	}
	fmt.Printf("%s %s\n", dim("opening"), bold(truncate(p.Title, 64)))
	return openPDF(pdf)
}

// cmdNotes opens your notes in $EDITOR.
func cmdNotes(args []string) error {
	dir, p, err := locate(strings.Join(args, " "))
	if err != nil {
		return err
	}
	notes := filepath.Join(dir, paper.NotesFile)

	// A library entry has no notes by design; send the user to a project copy.
	if _, err := os.Stat(notes); err != nil {
		return fmt.Errorf("%q has no notes file here — the library keeps no notes.\n"+
			"File it into a project first: cd <project> && fetchpaper add", p.Title)
	}

	editor := firstNonEmpty(os.Getenv("VISUAL"), os.Getenv("EDITOR"))
	if editor == "" {
		fmt.Println(path(notes))
		return nil
	}
	cmd := exec.Command(editor, notes)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func openExternal(p string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", p)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", p)
	default:
		cmd = exec.Command("xdg-open", p)
	}
	return cmd.Start()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// wrap breaks text at a width without splitting words.
func wrap(s string, width int, indent string) string {
	words := strings.Fields(s)
	var lines []string
	cur := indent
	for _, w := range words {
		if len(cur)+len(w)+1 > width && len(cur) > len(indent) {
			lines = append(lines, cur)
			cur = indent
		}
		if len(cur) > len(indent) {
			cur += " "
		}
		cur += w
	}
	if strings.TrimSpace(cur) != "" {
		lines = append(lines, cur)
	}
	return secondary(strings.Join(lines, "\n"))
}

func sortedByCount(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	for i := range keys {
		for j := i + 1; j < len(keys); j++ {
			if counts[keys[j]] > counts[keys[i]] ||
				(counts[keys[j]] == counts[keys[i]] && keys[j] < keys[i]) {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// openPDF opens a paper in your reader. Okular is preferred when present and
// is asked with --unique, so every paper lands in the one window — as a tab,
// when Okular's "open new files in tabs" is on. FETCHPAPER_READER overrides.
func openPDF(p string) error {
	if r := os.Getenv("FETCHPAPER_READER"); r != "" {
		argv := strings.Fields(r)
		return detach(exec.Command(argv[0], append(argv[1:], p)...))
	}
	if path, err := exec.LookPath("okular"); err == nil {
		return detach(exec.Command(path, "--unique", p))
	}
	return openExternal(p)
}

// detach starts a viewer without tying it to this terminal: its output would
// otherwise scribble over the browser, and quitting the browser would take
// the viewer down with it.
func detach(cmd *exec.Cmd) error {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	cmd.SysProcAttr = detachAttr()
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
