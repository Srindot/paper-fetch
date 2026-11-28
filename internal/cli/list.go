package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

func cmdInbox(args []string) error {
	captures, err := library.ScanInbox()
	if err != nil {
		return err
	}
	if len(captures) == 0 {
		fmt.Printf("%s  %s\n", secondary("Inbox is empty."), dim(shortenPath(library.Inbox())))
		return nil
	}

	fmt.Printf("%s  %s\n\n", accent(fmt.Sprintf("%d pending", len(captures))), dim(shortenPath(library.Inbox())))
	for i, c := range captures {
		fmt.Printf("%s %s\n", dim(fmt.Sprintf("%3d", i+1)), bold(truncate(c.Title(), 68)))
		if sub := c.Subtitle(); sub != "" {
			fmt.Printf("    %s\n", renderSubtitle(sub))
		}
		if c.Sidecar == nil {
			fmt.Printf("    %s\n", dim("no capture metadata — will be read from the document"))
		}
	}
	fmt.Printf("\n%s\n", dim("File into the current directory with: fetchpaper add"))
	return nil
}

// renderSubtitle tints the tag portion so it reads apart from the authors.
func renderSubtitle(s string) string {
	if i := strings.Index(s, "#"); i >= 0 {
		return secondary(s[:i]) + tagged(s[i:])
	}
	return secondary(s)
}

func cmdList(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	tag := fs.String("tag", "", "only papers carrying this tag")
	full := fs.Bool("l", false, "show paths and identifiers")
	if err := fs.Parse(args); err != nil {
		return errSilent
	}

	ix, err := index.Load()
	if err != nil {
		return err
	}
	entries := filterTag(ix.Search(strings.Join(fs.Args(), " ")), *tag)
	if len(entries) == 0 {
		fmt.Println(secondary("No papers found."))
		return nil
	}
	printEntries(entries, *full)
	return nil
}

func cmdSearch(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: fetchpaper search <terms>")
	}
	ix, err := index.Load()
	if err != nil {
		return err
	}
	entries := ix.Search(strings.Join(args, " "))
	if len(entries) == 0 {
		fmt.Println(secondary("Nothing matched."))
		return nil
	}
	printEntries(entries, false)
	return nil
}

func cmdTags(args []string) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}
	counts := map[string]int{}
	for _, e := range ix.Entries {
		for _, t := range e.Tags {
			counts[t]++
		}
	}
	if len(counts) == 0 {
		fmt.Println(secondary("No tags yet."))
		return nil
	}
	for _, t := range sortedByCount(counts) {
		fmt.Printf("%s %s\n", dim(fmt.Sprintf("%4d", counts[t])), tagged("#"+t))
	}
	return nil
}

func filterTag(entries []index.Entry, tag string) []index.Entry {
	tag = normalizeTag(tag)
	if tag == "" {
		return entries
	}
	var out []index.Entry
	for _, e := range entries {
		for _, t := range e.Tags {
			if normalizeTag(t) == tag {
				out = append(out, e)
				break
			}
		}
	}
	return out
}

func printEntries(entries []index.Entry, full bool) {
	for _, e := range entries {
		line := bold(truncate(e.Title, 70))
		if e.Year > 0 {
			line += "  " + year(fmt.Sprint(e.Year))
		}
		fmt.Println(line)

		if e.Authors != "" {
			fmt.Printf("  %s\n", secondary(truncate(e.Authors, 74)))
		}
		if len(e.Tags) > 0 {
			fmt.Printf("  %s\n", tagged("#"+strings.Join(e.Tags, " #")))
		}
		if full {
			if id := identifierOf(e); id != "" {
				fmt.Printf("  %s\n", dim(id))
			}
			fmt.Printf("  %s %s\n", dim("library"), path(shortenPath(e.LibraryPath)))
		}
		for _, u := range e.UsedIn {
			fmt.Printf("  %s %s\n", dim(gArrow()), path(shortenPath(u)))
		}
		fmt.Println()
	}
	fmt.Printf("%s\n", dim(fmt.Sprintf("%d paper(s)", len(entries))))
}

func identifierOf(e index.Entry) string {
	switch {
	case e.DOI != "":
		return "doi:" + e.DOI
	case e.ArxivID != "":
		return "arXiv:" + e.ArxivID
	}
	return ""
}

func cmdStatus(args []string) error {
	cwd, _ := os.Getwd()

	captures, _ := library.ScanInbox()
	ix, err := index.Load()
	if err != nil {
		return err
	}

	fmt.Printf("%s %s\n\n", accent("fetchpaper"), dim(Version))
	fmt.Printf("  %s %s %s\n", dim("library"), path(shortenPath(library.Root())),
		secondary(fmt.Sprintf("(%d papers)", len(ix.Entries))))
	fmt.Printf("  %s %s %s\n", dim("inbox  "), path(shortenPath(library.Inbox())), pendingLabel(len(captures)))

	fmt.Printf("\n%s %s\n", bold("Here"), dim(shortenPath(cwd)))
	local := localPapers(cwd)
	if len(local) == 0 {
		fmt.Printf("  %s\n", dim("no papers in this directory"))
	}
	for _, p := range local {
		line := fmt.Sprintf("  %s %s", dim(gBullet()), truncate(p.Title, 66))
		if p.Year > 0 {
			line += "  " + year(fmt.Sprint(p.Year))
		}
		fmt.Println(line)
	}

	if n := countLowConfidence(ix); n > 0 {
		fmt.Printf("\n%s %s\n", warn(gWarn()),
			secondary(fmt.Sprintf("%d paper(s) have uncertain metadata — run 'fetchpaper doctor'", n)))
	}
	if len(captures) > 0 {
		fmt.Printf("\n%s\n", dim("File pending captures with: fetchpaper add"))
	}
	return nil
}

func pendingLabel(n int) string {
	if n == 0 {
		return dim("(empty)")
	}
	return warn(fmt.Sprintf("(%d pending)", n))
}

// localPapers lists paper directories directly inside dir.
func localPapers(dir string) []*paper.Paper {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []*paper.Paper
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if p, err := paper.LoadInfo(filepath.Join(dir, e.Name())); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func countLowConfidence(ix *index.Index) int {
	n := 0
	for _, e := range ix.Entries {
		if e.LibraryPath == "" {
			continue
		}
		if pr, err := paper.LoadProvenance(e.LibraryPath); err == nil && pr.Confidence == paper.Low {
			n++
		}
	}
	return n
}

func shortenPath(p string) string {
	if p == "" {
		return ""
	}
	if h, err := os.UserHomeDir(); err == nil && strings.HasPrefix(p, h) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}
