package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/contents"
	"github.com/srindot/paper-fetch/internal/extract"
	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
	"github.com/srindot/paper-fetch/internal/resolve"
	"github.com/srindot/paper-fetch/internal/source"
)

func cmdAdd(args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	var (
		last        = fs.Bool("last", false, "file the most recent capture without prompting")
		all         = fs.Bool("all", false, "file every pending capture")
		libraryOnly = fs.Bool("library-only", false, "add to the library without copying here")
		tags        = fs.String("tags", "", "comma-separated tags to attach")
		keep        = fs.Bool("keep", false, "keep the source file in the inbox after filing")
	)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, `usage: fetchpaper add [flags] [url | doi | arxiv-id | file]

With no argument, choose from pending captures and the library.
The paper is filed into the current directory.

`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return errSilent
	}

	dest, err := os.Getwd()
	if err != nil {
		return err
	}

	opts := addOptions{
		dest:        dest,
		libraryOnly: *libraryOnly,
		tags:        splitTags(*tags),
		keepSource:  *keep,
	}

	if fs.NArg() > 0 {
		return addFromInput(strings.Join(fs.Args(), " "), opts)
	}

	captures, err := library.ScanInbox()
	if err != nil {
		return err
	}

	switch {
	case *all:
		if len(captures) == 0 {
			fmt.Println("Inbox is empty.")
			return nil
		}
		return addCaptures(captures, opts)
	case *last:
		if len(captures) == 0 {
			return fmt.Errorf("inbox is empty")
		}
		return addCaptures(captures[:1], opts)
	}

	return addInteractive(captures, opts)
}

type addOptions struct {
	dest        string
	libraryOnly bool
	tags        []string
	keepSource  bool

	// src is set when the user named the paper on the command line, in which
	// case it overrides anything inferred from a capture.
	src *source.Source
}

func addCaptures(cs []library.Capture, opts addOptions) error {
	for i, c := range cs {
		if i > 0 {
			fmt.Println()
		}
		if err := addOne(c, opts); errors.Is(err, errSkipped) {
			infof("skipped %s", filepath.Base(c.PDFPath))
		} else if err != nil {
			warnf("%s: %v", filepath.Base(c.PDFPath), err)
		}
	}
	return nil
}

// addFromInput handles a URL, identifier or local file given on the command
// line. The command line must always work: it is the path that does not depend
// on the browser extension still functioning.
func addFromInput(in string, opts addOptions) error {
	src, err := source.Classify(in)
	if err != nil {
		return err
	}
	if src.Kind == source.Unknown {
		return fmt.Errorf("cannot tell what %q is: expected a URL, a DOI, an arXiv id, or a file path", in)
	}
	return addOne(library.Capture{PDFPath: localPath(src), Sidecar: nil}, opts.withSource(src))
}

func localPath(src source.Source) string {
	if src.Kind == source.LocalPDF {
		return src.Path
	}
	return ""
}

func (o addOptions) withSource(src source.Source) addOptions {
	o.src = &src
	return o
}

// addOne runs the whole pipeline for a single paper.
func addOne(c library.Capture, opts addOptions) error {
	tmp, err := os.MkdirTemp("", "fetchpaper-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	src := opts.resolveSource(c)
	pdfPath := c.PDFPath

	// Metadata first when an identifier is already known: it tells us where the
	// best copy of the document lives before anything is downloaded.
	var res *resolve.Result
	if src.ArxivID != "" || src.DOI != "" || src.Site != nil {
		res, err = resolve.Resolve(src, resolve.Options{Log: logWriter()})
		if err != nil {
			infof("metadata lookup failed: %v", err)
		}
	}

	ix, err := index.Load()
	if err != nil {
		return err
	}

	// Check for a copy we already hold before fetching anything. Re-adding a
	// paper to a second project is a common gesture and should cost nothing.
	var known string
	if res != nil {
		if e, ok := ix.FindDuplicate(res.Paper); ok && paper.IsPaperDir(e.LibraryPath) {
			known = e.LibraryPath
			if pdfPath == "" {
				pdfPath = existing(filepath.Join(known, paper.PDFFile))
			}
		}
	}

	if pdfPath == "" {
		dl := downloadURL(src, res)
		if dl == "" {
			return fmt.Errorf("no document to download")
		}
		infof("downloading %s", dl)
		dst := filepath.Join(tmp, "paper.pdf")
		if err := fetch.PDF(dl, dst); err != nil {
			var notPDF *fetch.ErrNotPDF
			if asErr(err, &notPDF) {
				infof("%v", err)
				infof("the publisher served a page rather than a file; download it in your browser and pass the path")
			} else {
				infof("download failed: %v", err)
			}
			if res == nil {
				return fmt.Errorf("could not obtain the paper")
			}
			infof("continuing with metadata only")
		} else {
			pdfPath = dst
		}
	}

	// Without an identifier, the document itself is the only lead.
	if res == nil {
		res, err = resolve.Resolve(src, resolve.Options{PDFPath: pdfPath, Log: logWriter()})
		if err != nil {
			return err
		}
	}

	p := res.Paper
	applySidecar(p, c.Sidecar)
	p.Tags = mergeTags(p.Tags, opts.tags)
	if p.URL == "" {
		p.URL = src.URL
	}

	// A document we could not identify is never filed under a guess without
	// saying so: the title becomes the directory name and the citation key,
	// and nothing re-derives those once they are wrong.
	if needsIdentifying(p, res.Confidence) {
		if err := identify(p, pdfPath, src.URL); err != nil {
			return err
		}
		if res.Confidence == paper.Low && p.Title != "" && p.Title != "Untitled" {
			res.From, res.Confidence = res.From+" + you", paper.Medium
		}
	}

	if err := p.Valid(); err != nil {
		return err
	}

	hash := ""
	if pdfPath != "" {
		hash, _ = fetch.Hash(pdfPath)
	}
	if p.ID == "" {
		if hash != "" {
			p.ID = "sha256:" + hash[:16]
		} else {
			p.ID = "title:" + paper.Slug(p.Title, 40)
		}
	}

	libDir, reused, err := ensureInLibrary(ix, p, res, pdfPath, hash, src)
	if err != nil {
		return err
	}
	if reused {
		infof("already in the library: %s", filepath.Base(libDir))
	}

	fmt.Printf("%s %s\n", ok(gCheck()), bold(p.Title))
	fmt.Printf("  %s", secondary(p.AuthorLine()))
	if p.Year > 0 {
		fmt.Printf("  %s", year(fmt.Sprint(p.Year)))
	}
	fmt.Println()
	if len(p.Tags) > 0 {
		fmt.Printf("  %s\n", tagged("#"+strings.Join(p.Tags, " #")))
	}
	fmt.Printf("  %s %s\n", dim("metadata"), secondary(res.From+" ("+string(res.Confidence)+")"))

	if !opts.libraryOnly {
		projDir, err := copyIntoProject(libDir, opts.dest, p)
		if err != nil {
			return err
		}
		fmt.Printf("  %s %s\n", dim("filed   "), path(relativeTo(opts.dest, projDir)))

		pr, _ := paper.LoadProvenance(libDir)
		pr.UsedIn = appendUnique(pr.UsedIn, projDir)
		_ = paper.SaveProvenance(libDir, pr)

		// The directory describes itself: contents.md is appended to, so it
		// also picks up anything filed here before this feature existed.
		if n, err := contents.Update(opts.dest); err != nil {
			warnf("could not update %s: %v", contents.File, err)
		} else if n > 0 {
			fmt.Printf("  %s %s\n", dim("listed  "), path(relativeTo(opts.dest, filepath.Join(opts.dest, contents.File))))
		}
	} else {
		fmt.Printf("  %s %s\n", dim("library "), path(shortenPath(libDir)))
	}

	pr, _ := paper.LoadProvenance(libDir)
	ix.Upsert(index.EntryFor(p, pr, libDir))
	if err := ix.Save(); err != nil {
		warnf("could not update the index: %v", err)
	}

	if c.PDFPath != "" && !opts.keepSource && isInInbox(c.PDFPath) {
		if err := library.Consume(c); err != nil {
			warnf("could not clear the capture from the inbox: %v", err)
		}
	}
	return nil
}

// ensureInLibrary puts the paper in the canonical store, or finds it there.
//
// The library holds only immutable content: the pristine PDF, the record, the
// extracted text and the citation entry. Notes never live here, which is what
// makes it safe for a project to hold its own copy.
func ensureInLibrary(ix *index.Index, p *paper.Paper, res *resolve.Result, pdfPath, hash string, src source.Source) (string, bool, error) {
	if e, ok := ix.FindDuplicate(p); ok && e.LibraryPath != "" {
		if paper.IsPaperDir(e.LibraryPath) {
			return e.LibraryPath, true, nil
		}
	}

	root := library.Root()
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", false, err
	}
	libDir := library.UniqueDir(root, p.DirName())

	fulltext, ftFrom := "", "none"
	if pdfPath != "" {
		if txt, err := extract.Fulltext(pdfPath); err == nil && strings.TrimSpace(txt) != "" {
			fulltext, ftFrom = txt, "pdftotext"
		} else if err != nil {
			infof("text extraction failed: %v", err)
		}
	}

	entry, bibFrom := bib.For(p)

	prov := &paper.Provenance{
		LibraryID:    p.ID,
		MetadataFrom: res.From,
		Confidence:   res.Confidence,
		FulltextFrom: ftFrom,
		SourceURL:    src.URL,
		ContentHash:  hash,
		AddedAt:      time.Now(),
	}

	err := library.Write(libDir, library.Contents{
		Paper:      p,
		Provenance: prov,
		PDFPath:    pdfPath,
		Fulltext:   fulltext,
		BibTeX:     entry,
		WithNotes:  false, // the library never holds anything you might edit
	})
	if err != nil {
		return "", false, err
	}
	infof("bibtex from %s", bibFrom)
	return libDir, false, nil
}

// copyIntoProject places a working copy beside your writing. Real files, not
// links, so the project stays portable and survives the library being gone.
func copyIntoProject(libDir, dest string, p *paper.Paper) (string, error) {
	projDir := filepath.Join(dest, p.DirName())
	if paper.IsPaperDir(projDir) {
		return projDir, nil // already here; notes preserved
	}
	projDir = library.UniqueDir(dest, p.DirName())

	fulltext := readFileOr(filepath.Join(libDir, paper.FulltextFile), "")
	fulltext = stripGeneratedHeader(fulltext)

	return projDir, library.Write(projDir, library.Contents{
		Paper:      p,
		Provenance: projectProvenance(libDir, p),
		PDFPath:    existing(filepath.Join(libDir, paper.PDFFile)),
		Fulltext:   fulltext,
		BibTeX:     readFileOr(filepath.Join(libDir, paper.BibFile), ""),
		WithNotes:  true,
	})
}

func projectProvenance(libDir string, p *paper.Paper) *paper.Provenance {
	pr, err := paper.LoadProvenance(libDir)
	if err != nil || pr == nil {
		pr = &paper.Provenance{AddedAt: time.Now()}
	}
	cp := *pr
	cp.UsedIn = nil
	cp.LibraryID = p.ID
	return &cp
}

// applySidecar fills gaps from what the browser saw on the page. It never
// overwrites a value an authority supplied.
func applySidecar(p *paper.Paper, s *library.Sidecar) {
	if s == nil {
		return
	}
	if p.Title == "" || p.Title == "Untitled" {
		if s.Title != "" {
			p.Title = s.Title
		}
	}
	if len(p.Authors) == 0 {
		for _, a := range s.Authors {
			if strings.TrimSpace(a) != "" {
				p.Authors = append(p.Authors, paper.ParseName(a))
			}
		}
	}
	if p.Abstract == "" {
		p.Abstract = s.Abstract
	}
	if p.DOI == "" {
		p.DOI = s.DOI
	}
	if p.ArxivID == "" {
		p.ArxivID = s.ArxivID
	}
	if p.Journal == "" {
		p.Journal = s.Journal
	}
	if p.URL == "" {
		p.URL = s.URL
	}
	if p.Year == 0 && len(s.Date) >= 4 {
		p.Year = atoiSafe(s.Date[:4])
	}
	p.Tags = mergeTags(p.Tags, s.Tags)
}

// resolveSource decides what we are working with, preferring identifiers the
// browser already captured over anything we would have to guess.
func (o addOptions) resolveSource(c library.Capture) source.Source {
	if o.src != nil {
		return *o.src
	}
	s := source.Source{Kind: source.LocalPDF, Path: c.PDFPath, Raw: c.PDFPath}
	if c.Sidecar != nil {
		s.URL = c.Sidecar.URL
		s.DOI = c.Sidecar.DOI
		s.ArxivID = c.Sidecar.ArxivID
		if s.ArxivID == "" && s.URL != "" {
			if id := source.ArxivIDFrom(s.URL); id != "" && strings.Contains(s.URL, "arxiv.org") {
				s.ArxivID = id
			}
		}
	}
	return s
}

// downloadURL picks the best copy to fetch, which may be an open-access version
// of a paper whose publisher page is closed.
func downloadURL(src source.Source, res *resolve.Result) string {
	if src.Kind == source.Arxiv && src.ArxivID != "" {
		return source.ArxivPDFURL(src.ArxivID)
	}
	if res != nil && res.Paper != nil && res.Paper.ArxivID != "" {
		return source.ArxivPDFURL(res.Paper.ArxivID)
	}
	if src.DOI != "" {
		if info, err := resolve.OpenAlex(src.DOI); err == nil {
			if info.ArxivID != "" {
				infof("found an open arXiv copy: %s", info.ArxivID)
				return source.ArxivPDFURL(info.ArxivID)
			}
			if info.OAPDFURL != "" {
				infof("found an open-access copy")
				return info.OAPDFURL
			}
		}
	}
	return src.URL
}
