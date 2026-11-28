package cli

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
	"github.com/srindot/paper-fetch/internal/resolve"
	"github.com/srindot/paper-fetch/internal/source"
)

// cmdFix re-identifies a paper that was filed badly.
//
// Records are written once and never rewritten, which protects hand edits but
// leaves no way to repair a bad one: the directory name, the citation key and
// the .bib entry all come from the title, and a paper filed as "Untitled"
// stays wrong in four places. This is the deliberate act that corrects it.
func cmdFix(args []string) error {
	fs := flag.NewFlagSet("fix", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	title := fs.String("title", "", "the correct title, instead of being asked")
	var (
		doi    = fs.String("doi", "", "resolve from this DOI")
		arxiv  = fs.String("arxiv", "", "resolve from this arXiv id")
		dryRun = fs.Bool("n", false, "show what would change, change nothing")
		yes    = fs.Bool("y", false, "do not ask before renaming")
	)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `usage: fetchpaper fix [flags] [terms]

Re-resolves a paper's metadata and renames its directory to match.
Every copy is renamed, in the library and in each project holding one.

`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return errSilent
	}

	dir, p, err := locate(strings.Join(fs.Args(), " "))
	if err != nil {
		return err
	}

	fmt.Printf("\n%s %s\n", dim("currently"), bold(truncate(p.Title, 62)))
	fmt.Printf("  %s %s\n", dim("here    "), path(shortenPath(dir)))

	fixed, err := reresolve(dir, p, *doi, *arxiv, *title)
	if err != nil {
		return err
	}
	if fixed == nil {
		fmt.Printf("\n%s\n", secondary("Nothing changed."))
		return nil
	}

	fmt.Printf("\n%s %s\n", ok(gCheck()), bold(fixed.Title))
	fmt.Printf("  %s\n", secondary(fixed.AuthorLine()))

	return rewrite(dir, p, fixed, *dryRun, *yes)
}

// confirm lists what is about to be renamed and waits for a yes.
//
// fix reaches outside the library: a paper's copies live in whatever projects
// you filed it into, and those are real working directories. Renaming someone's
// working directory is not something to do on the strength of a search term.
func confirm(dirs []string, fixed *paper.Paper, auto bool) (bool, error) {
	var changing []string
	for _, d := range dirs {
		if paper.IsPaperDir(d) && filepath.Base(d) != fixed.DirName() {
			changing = append(changing, d)
		}
	}
	if len(changing) == 0 || auto {
		return true, nil
	}

	fmt.Printf("\n%s\n", secondary(fmt.Sprintf("%d director(ies) will be renamed to %s:", len(changing), fixed.DirName())))
	for _, d := range changing {
		fmt.Printf("  %s\n", path(shortenPath(d)))
	}
	if !interactive() {
		return false, fmt.Errorf("refusing to rename without a terminal; pass -y to confirm")
	}

	fmt.Printf("\n%s %s ", accent(gBullet()), dim("rename them? [y/N]"))
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		fmt.Println()
		return false, nil
	}
	return strings.EqualFold(strings.TrimSpace(line), "y"), nil
}

// reresolve tries, in order, what the user supplied, then the identifiers the
// record already holds, then the source it came from, then asking.
func reresolve(dir string, p *paper.Paper, doi, arxiv, title string) (*paper.Paper, error) {
	pr, _ := paper.LoadProvenance(dir)
	pdf := existing(filepath.Join(dir, paper.PDFFile))

	switch {
	case arxiv != "":
		return resolve.Arxiv(arxiv)
	case doi != "":
		return resolve.Crossref(doi)
	}

	// The source URL is the best lead: a site identifier in it resolves
	// outright, and this is exactly what older records never tried.
	if pr != nil && pr.SourceURL != "" {
		src, err := source.Classify(pr.SourceURL)
		if err == nil && (src.DOI != "" || src.ArxivID != "" || src.Site != nil) {
			infof("re-resolving from %s", truncate(pr.SourceURL, 58))
			if res, err := resolve.Resolve(src, resolve.Options{PDFPath: pdf, Log: logWriter()}); err == nil {
				if res.Confidence != paper.Low {
					return res.Paper, nil
				}
			}
		}
	}

	if title == "" {
		if !interactive() {
			return nil, fmt.Errorf("could not re-resolve it; pass -title, -doi or -arxiv")
		}
		fresh := &paper.Paper{}
		if err := identify(fresh, pdf, urlOf(pr, p)); err != nil {
			return nil, err
		}
		if fresh.Title == "" {
			return nil, nil
		}
		return merged(p, fresh), nil
	}

	fresh := &paper.Paper{}
	applyTitle(fresh, title)
	return merged(p, fresh), nil
}

func urlOf(pr *paper.Provenance, p *paper.Paper) string {
	if pr != nil && pr.SourceURL != "" {
		return pr.SourceURL
	}
	return p.URL
}

// merged keeps what the old record got right — your tags above all — and takes
// the bibliographic facts from the new one.
func merged(old, fresh *paper.Paper) *paper.Paper {
	out := *fresh
	out.Tags = mergeTags(old.Tags, fresh.Tags)
	if out.URL == "" {
		out.URL = old.URL
	}
	if out.ID == "" {
		out.ID = old.ID
	}
	if out.Type == "" {
		out.Type = paper.TypeUnknown
	}
	return &out
}

// rewrite replaces the record and renames every copy of the paper.
func rewrite(dir string, old, fixed *paper.Paper, dryRun, yes bool) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}

	// Every directory holding this paper, so none is left under the old name.
	dirs := []string{dir}
	if e, ok := ix.FindDuplicate(old); ok {
		if e.LibraryPath != "" {
			dirs = appendUnique(dirs, e.LibraryPath)
		}
		for _, u := range e.UsedIn {
			dirs = appendUnique(dirs, u)
		}
	}

	if dryRun {
		fmt.Printf("\n%s\n", secondary("Dry run — nothing was changed. These would be updated:"))
		for _, d := range dirs {
			if paper.IsPaperDir(d) {
				fmt.Printf("  %s %s %s\n", path(shortenPath(d)), dim(gArrow()), accent(fixed.DirName()))
			}
		}
		return nil
	}

	okToGo, err := confirm(dirs, fixed, yes)
	if err != nil {
		return err
	}
	if !okToGo {
		fmt.Printf("%s\n", dim("nothing changed"))
		return nil
	}

	moved := map[string]string{}
	for _, d := range dirs {
		if !paper.IsPaperDir(d) {
			continue
		}
		nd, err := repoint(d, fixed)
		if err != nil {
			warnf("%s: %v", shortenPath(d), err)
			continue
		}
		moved[d] = nd
		if nd != d {
			fmt.Printf("  %s %s\n", dim("renamed "), path(shortenPath(nd)))
		} else {
			fmt.Printf("  %s %s\n", dim("updated "), path(shortenPath(nd)))
		}
	}
	if len(moved) == 0 {
		return fmt.Errorf("could not update any copy")
	}

	// Rebuild rather than patch: paths and the identity both changed, and the
	// index is a cache precisely so this is always safe.
	if _, err := ix.Rebuild(); err != nil {
		return err
	}
	if err := ix.Save(); err != nil {
		return err
	}

	// contents.md names the paper too; refresh every project it is filed in.
	for _, nd := range moved {
		if parent := filepath.Dir(nd); !isLibraryDir(parent) {
			_, _ = contentsUpdate(parent)
		}
	}
	fmt.Printf("\n%s\n", dim("Run 'fetchpaper contents' in a project if its contents.md still shows the old name."))
	return nil
}

// repoint rewrites a paper directory's record in place and renames it.
func repoint(dir string, fixed *paper.Paper) (string, error) {
	cp := *fixed
	pr, _ := paper.LoadProvenance(dir)

	// SaveInfo refuses to overwrite, so replacing a record is an explicit act.
	if err := os.Remove(filepath.Join(dir, paper.InfoFile)); err != nil && !os.IsNotExist(err) {
		return dir, err
	}
	if err := paper.SaveInfo(dir, &cp); err != nil {
		return dir, err
	}

	// The citation entry is derived from the record, so it is wrong too.
	if entry, from := bib.For(&cp); entry != "" {
		_ = os.WriteFile(filepath.Join(dir, paper.BibFile), []byte(strings.TrimSpace(entry)+"\n"), 0o644)
		infof("bibtex from %s", from)
	}

	if pr != nil {
		pr.MetadataFrom, pr.Confidence = "fix", paper.High
		pr.LibraryID = cp.ID
		_ = paper.SaveProvenance(dir, pr)
	}

	want := filepath.Join(filepath.Dir(dir), cp.DirName())
	if want == dir {
		return dir, nil
	}
	if _, err := os.Stat(want); err == nil {
		return dir, nil // a directory is already there; leave this one alone
	}
	if err := os.Rename(dir, want); err != nil {
		return dir, err
	}
	return want, nil
}

func isLibraryDir(dir string) bool {
	a, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	b, err := filepath.Abs(library.Root())
	return err == nil && a == b
}
