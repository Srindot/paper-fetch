package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
	"github.com/srindot/paper-fetch/internal/resolve"
	"github.com/srindot/paper-fetch/internal/source"
)

// cmdAdd attaches a paper to the directory you are standing in.
//
// Most papers arrive through the browser — see `fetchpaper serve` — and are
// already in the library, so the common form names one:
//
//	fetchpaper add glauert
//
// The acquiring forms exist for when there is no browser in the loop: a link
// you already have, or a PDF you downloaded by hand after a capture failed.
//
//	fetchpaper add https://arxiv.org/abs/2006.11239
//	fetchpaper add 10.1177/0278364913495721
//	fetchpaper add ~/Downloads/paper.pdf
func cmdAdd(args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	tagList := fs.String("tag", "", "comma-separated tags to apply")
	note := fs.String("note", "", "why you are adding this, written into notes.md")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) == 0 {
		return fmt.Errorf("say what to add: a term from a paper in your library, a URL, a DOI, or a file")
	}

	dest, err := os.Getwd()
	if err != nil {
		return err
	}
	input := strings.Join(rest, " ")
	tags := splitTags(*tagList)

	// A link, identifier or file is something to acquire. Anything else names
	// a paper you already own.
	if src, err := source.Classify(input); err == nil && src.Kind != source.Unknown {
		return acquire(src, dest, tags, *note)
	}
	return attachFromLibrary(input, dest, tags, *note)
}

// attachFromLibrary links a paper you already own into this project. This is the
// normal path: the browser put it in the library, you decide later where it is
// cited.
func attachFromLibrary(query, dest string, tags []string, note string) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}
	matches := ix.Search(query)
	switch len(matches) {
	case 0:
		return fmt.Errorf("nothing in the library matches %q", query)
	case 1:
	default:
		fmt.Fprintf(os.Stderr, "%s %d papers match %q:\n\n", warn(gWarn()), len(matches), query)
		for _, m := range matches {
			fmt.Fprintf(os.Stderr, "  %s %s\n", dim(gBullet()), truncate(m.Title, 66))
		}
		return errSilent
	}

	e := matches[0]
	if e.LibraryPath == "" {
		return fmt.Errorf("%q has no copy in the library", e.Title)
	}
	p, err := paper.LoadInfo(e.LibraryPath)
	if err != nil {
		return err
	}
	if len(tags) > 0 {
		p.Tags = mergeTags(p.Tags, tags)
		// SaveInfo never overwrites, so this used to drop the tags silently.
		if err := paper.SetTags(e.LibraryPath, p.Tags); err != nil {
			return err
		}
	}

	dir, err := linkIntoProject(e.LibraryPath, dest, p, note)
	if err != nil {
		return err
	}
	refreshIndex()
	report(p, dir, "library")
	return nil
}

// acquire fetches a paper the command line was given directly, stores it in
// the library, and links it here.
func acquire(src source.Source, dest string, tags []string, note string) error {
	var logw *os.File
	if !quiet {
		logw = os.Stderr
	}
	opt := resolve.Options{}
	if logw != nil {
		opt.Log = logw
	}

	pdfPath := ""
	staged := ""
	if src.Kind == source.LocalPDF {
		pdfPath = src.Path
	} else {
		tmp, err := os.CreateTemp("", "fetchpaper-*.pdf")
		if err != nil {
			return err
		}
		staged = tmp.Name()
		tmp.Close()

		url := src.DownloadURL()
		infof("downloading %s", url)
		if err := fetch.PDF(url, staged); err != nil {
			os.Remove(staged)
			// No document, no save. Metadata alone is the state that made this
			// tool feel broken; see docs/CONNECTOR.md.
			return fmt.Errorf("could not download the paper: %v\n"+
				"  open %s in your browser, save the PDF, then:\n"+
				"  fetchpaper add <the file>", err, src.URL)
		}
		pdfPath = staged
	}
	opt.PDFPath = pdfPath

	res, err := resolve.Resolve(src, opt)
	if err != nil || res == nil || res.Paper == nil {
		if staged != "" {
			os.Remove(staged)
		}
		return fmt.Errorf("could not identify this document: %v", err)
	}
	p := res.Paper
	if needsIdentifying(p, res.Confidence) {
		if err := identify(p, pdfPath, src.URL); err != nil {
			if staged != "" {
				os.Remove(staged)
			}
			return err
		}
	}
	if len(tags) > 0 {
		p.Tags = mergeTags(p.Tags, tags)
	}

	lib, existed, err := storeInLibrary(p, pdfPath, res.From, src.URL)
	if staged != "" {
		os.Remove(staged)
	}
	if err != nil {
		return err
	}
	if existed {
		if known, err := paper.LoadInfo(lib); err == nil {
			p = known
		}
	}

	dir, err := linkIntoProject(lib, dest, p, note)
	if err != nil {
		return err
	}
	refreshIndex()
	report(p, dir, res.From)
	return nil
}

// report prints the one stanza that says what happened.
func report(p *paper.Paper, dir, from string) {
	rel := dir
	if cwd, err := os.Getwd(); err == nil {
		if r, err := filepath.Rel(cwd, dir); err == nil && !strings.HasPrefix(r, "..") {
			rel = "./" + r
		}
	}
	fmt.Printf("%s %s\n", ok(gCheck()), bold(truncate(p.Title, 64)))
	line := "  " + secondary(p.AuthorLine())
	if p.Year > 0 {
		line += "  " + year(fmt.Sprint(p.Year))
	}
	fmt.Println(line)
	if len(p.Tags) > 0 {
		fmt.Printf("  %s\n", tagged("#"+strings.Join(p.Tags, " #")))
	}
	fmt.Printf("  %s %s\n", dim("from    "), secondary(from))
	fmt.Printf("  %s %s\n", dim("here    "), path(rel))
	fmt.Printf("  %s %s\n", dim("library "), path(tildeHome(library.Root())))
}
