package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/contents"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// cmdReindex rebuilds the cache from the filesystem. The fact that this is
// possible at all is what lets the index be deleted without consequence.
func cmdReindex(args []string) error {
	ix := index.New()
	n, err := ix.Rebuild()
	if err != nil {
		return err
	}
	if err := ix.Save(); err != nil {
		return err
	}
	fmt.Printf("%s %s\n", ok(gCheck()), secondary(fmt.Sprintf("indexed %d paper(s) from %s", n, shortenPath(library.Root()))))
	return nil
}

// cmdDoctor reports what needs a human: uncertain metadata, missing files, and
// project copies that have been moved or deleted.
func cmdDoctor(args []string) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}

	var lowConf, missing, stale int
	for id, e := range ix.Entries {
		if e.LibraryPath == "" || !paper.IsPaperDir(e.LibraryPath) {
			fmt.Printf("%s %s\n", warn("missing  "), truncate(e.Title, 60))
			fmt.Printf("  %s\n", dim("library copy is gone; run 'fetchpaper reindex'"))
			missing++
			continue
		}

		pr, err := paper.LoadProvenance(e.LibraryPath)
		if err != nil {
			continue
		}

		if pr.Confidence == paper.Low {
			fmt.Printf("%s %s\n", warn("uncertain"), truncate(e.Title, 60))
			fmt.Printf("  %s\n", dim("metadata was guessed from the document — check "+
				filepath.Join(shortenPath(e.LibraryPath), paper.InfoFile)))
			lowConf++
		}

		// Prune project references that no longer exist. UsedIn is a cache like
		// everything else here, so repairing it is safe.
		var live []string
		for _, u := range pr.UsedIn {
			if paper.IsPaperDir(u) {
				live = append(live, u)
			} else {
				stale++
			}
		}
		if len(live) != len(pr.UsedIn) {
			pr.UsedIn = live
			_ = paper.SaveProvenance(e.LibraryPath, pr)
			e.UsedIn = live
			ix.Entries[id] = e
		}
	}
	_ = ix.Save()

	fmt.Println()
	if lowConf+missing+stale == 0 {
		fmt.Printf("%s %s\n", ok(gCheck()), secondary(fmt.Sprintf("everything looks fine (%d papers)", len(ix.Entries))))
		return nil
	}
	fmt.Printf("%s\n", secondary(fmt.Sprintf("%d uncertain, %d missing, %d stale reference(s) cleaned", lowConf, missing, stale)))
	return nil
}

// cmdExport writes one .bib file for a whole corpus.
//
// Per-paper ref.bib files already exist on disk, so this is a convenience
// rather than the only way to get citations out: concatenating them by hand
// works too, which is the point.
func cmdExport(args []string) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}
	entries := ix.Search(strings.Join(args, " "))

	var b strings.Builder
	n := 0
	for _, e := range entries {
		if e.LibraryPath == "" {
			continue
		}
		if s := readFileOr(filepath.Join(e.LibraryPath, paper.BibFile), ""); s != "" {
			b.WriteString(strings.TrimSpace(s))
			b.WriteString("\n\n")
			n++
			continue
		}
		if p, err := paper.LoadInfo(e.LibraryPath); err == nil {
			b.WriteString(bib.Generate(p))
			b.WriteString("\n")
			n++
		}
	}
	fmt.Print(b.String())
	fmt.Fprintf(os.Stderr, "%s\n", dim(fmt.Sprintf("%d entries", n)))
	return nil
}

// cmdTag edits the tags of a paper directory. Tags must stay correctable: your
// sense of what a paper is about changes after you read it.
func cmdTag(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: fetchpaper tag <tag>... [-- <paper-dir>]")
	}

	dir := "."
	if i := indexOf(args, "--"); i >= 0 {
		if i+1 < len(args) {
			dir = args[i+1]
		}
		args = args[:i]
	}
	if !paper.IsPaperDir(dir) {
		return fmt.Errorf("%s is not a paper directory", dir)
	}

	p, err := paper.LoadInfo(dir)
	if err != nil {
		return err
	}

	var add, remove []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			remove = append(remove, normalizeTag(a[1:]))
		} else {
			add = append(add, normalizeTag(a))
		}
	}

	p.Tags = mergeTags(p.Tags, add)
	if len(remove) > 0 {
		p.Tags = without(p.Tags, remove)
	}

	// SaveInfo refuses to overwrite, so an intentional edit replaces the file.
	if err := os.Remove(filepath.Join(dir, paper.InfoFile)); err != nil {
		return err
	}
	if err := paper.SaveInfo(dir, p); err != nil {
		return err
	}

	fmt.Printf("%s %s\n", bold(p.Title), tagged("#"+strings.Join(p.Tags, " #")))

	if ix, err := index.Load(); err == nil {
		pr, _ := paper.LoadProvenance(dir)
		if e, ok := ix.Get(p.ID); ok {
			ix.Upsert(index.EntryFor(p, pr, e.LibraryPath))
			_ = ix.Save()
		}
	}
	return nil
}

func without(list, drop []string) []string {
	bad := map[string]bool{}
	for _, d := range drop {
		bad[d] = true
	}
	var out []string
	for _, s := range list {
		if !bad[s] {
			out = append(out, s)
		}
	}
	return out
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

// contentsUpdate is contents.Update, named locally so callers elsewhere in
// this package do not each need the import.
func contentsUpdate(dir string) (int, error) { return contents.Update(dir) }

// cmdContents brings contents.md up to date by hand, for a directory whose
// papers were filed before the file existed, or whose tags have since changed.
func cmdContents(args []string) error {
	dir := "."
	if len(args) > 0 {
		dir = args[0]
	}
	n, err := contents.Update(dir)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, contents.File)
	switch n {
	case 0:
		if _, statErr := os.Stat(file); statErr != nil {
			fmt.Printf("%s\n", secondary("No papers in this directory yet."))
			return nil
		}
		fmt.Printf("%s %s\n", secondary("Already up to date:"), path(file))
	case 1:
		fmt.Printf("%s %s %s\n", ok(gCheck()), secondary("1 entry added to"), path(file))
	default:
		fmt.Printf("%s %s %s\n", ok(gCheck()), secondary(fmt.Sprintf("%d entries added to", n)), path(file))
	}
	return nil
}
