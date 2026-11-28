package cli

import (
	"fmt"
	"path/filepath"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// fileFromLibrary copies a paper you already own into the current project.
//
// This is the payoff of keeping a canonical copy: starting a new chapter that
// cites a paper from an old one costs a keystroke, not a re-download, and the
// new copy arrives with an empty notes file of its own.
func fileFromLibrary(e index.Entry, opts addOptions) error {
	if e.LibraryPath == "" || !paper.IsPaperDir(e.LibraryPath) {
		return fmt.Errorf("library copy is missing; run 'fetchpaper reindex'")
	}

	p, err := paper.LoadInfo(e.LibraryPath)
	if err != nil {
		return err
	}
	if len(opts.tags) > 0 {
		p.Tags = mergeTags(p.Tags, opts.tags)
	}

	if opts.libraryOnly {
		return fmt.Errorf("already in the library: %s", filepath.Base(e.LibraryPath))
	}

	projDir, err := copyIntoProject(e.LibraryPath, opts.dest, p)
	if err != nil {
		return err
	}

	fmt.Printf("%s %s\n", ok(gCheck()), bold(p.Title))
	fmt.Printf("  %s\n", dim("copied from the library"))
	fmt.Printf("  %s %s\n", dim("filed   "), path(relativeTo(opts.dest, projDir)))

	pr, _ := paper.LoadProvenance(e.LibraryPath)
	pr.UsedIn = appendUnique(pr.UsedIn, projDir)
	_ = paper.SaveProvenance(e.LibraryPath, pr)

	ix, err := index.Load()
	if err == nil {
		ix.Upsert(index.EntryFor(p, pr, e.LibraryPath))
		_ = ix.Save()
	}
	return nil
}

func inboxDir() string { return library.Inbox() }
