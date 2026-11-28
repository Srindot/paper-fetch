package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/contents"
	"github.com/srindot/paper-fetch/internal/extract"
	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// storeInInbox writes one paper into the inbox: the single copy of everything
// you own. It is never called without a document, because a capture without
// one is a failure rather than a partial success — see docs/STORAGE.md.
//
// Returns the directory it created, and whether the paper was already there.
func storeInInbox(p *paper.Paper, pdfPath, metadataFrom, sourceURL string) (string, bool, error) {
	if p.Title == "" {
		return "", false, fmt.Errorf("no title: refusing to file a paper that cannot be named")
	}

	dir := filepath.Join(library.Root(), p.DirName())
	if paper.IsPaperDir(dir) {
		return dir, true, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", false, err
	}

	pdf := filepath.Join(dir, paper.PDFFile)
	if err := movePDF(pdfPath, pdf); err != nil {
		return "", false, err
	}

	// A paper with neither a DOI nor an arXiv id still needs a stable identity,
	// and the document itself is the only thing that can supply one.
	hash, _ := fetch.Hash(pdf)
	if p.ID == "" && hash != "" {
		p.ID = "sha256:" + hash[:16]
	}

	if text, err := extract.Fulltext(pdf); err == nil && text != "" {
		_ = os.WriteFile(filepath.Join(dir, paper.FulltextFile), []byte(extract.Clean(text)), 0o644)
	}

	if err := paper.SaveInfo(dir, p); err != nil {
		return "", false, err
	}

	entry, from := bib.For(p)
	_ = os.WriteFile(filepath.Join(dir, paper.BibFile), []byte(entry), 0o644)
	if from != "" && from != "generated" {
		metadataFrom += ", bibtex from " + from
	}

	err := paper.SaveProvenance(dir, &paper.Provenance{
		SchemaVersion: 1,
		MetadataFrom:  metadataFrom,
		Confidence:    paper.High,
		FulltextFrom:  "pdftotext",
		SourceURL:     sourceURL,
		ContentHash:   hash,
		AddedAt:       time.Now().UTC(),
	})
	return dir, false, err
}

// linkIntoProject hardlinks a paper from the inbox into a project directory.
// One copy on disk, but a real directory entry — so git, cp, tar and rsync all
// carry the content, and annotations made anywhere are seen everywhere.
func linkIntoProject(src, project string, p *paper.Paper, note string) (string, error) {
	dst := filepath.Join(project, p.DirName())
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}

	for _, name := range []string{paper.PDFFile, paper.FulltextFile} {
		from := filepath.Join(src, name)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		if err := hardlink(from, filepath.Join(dst, name)); err != nil {
			return "", err
		}
	}
	for _, name := range []string{paper.InfoFile, paper.BibFile} {
		from := filepath.Join(src, name)
		to := filepath.Join(dst, name)
		if _, err := os.Stat(to); err == nil {
			continue // never clobber what is already in a project
		}
		if _, err := os.Stat(from); err == nil {
			_ = copyFile(from, to)
		}
	}

	inboxProv, _ := paper.LoadProvenance(src)
	prov := &paper.Provenance{SchemaVersion: 1, MetadataFrom: "inbox", Confidence: paper.High}
	if inboxProv != nil {
		prov.MetadataFrom = inboxProv.MetadataFrom
		prov.Confidence = inboxProv.Confidence
		prov.FulltextFrom = inboxProv.FulltextFrom
		prov.SourceURL = inboxProv.SourceURL
	}
	prov.AddedAt = time.Now().UTC()
	_ = paper.SaveProvenance(dst, prov)

	// The note typed in the browser is why you saved the paper, written at the
	// one moment you still remember it.
	notes := filepath.Join(dst, paper.NotesFile)
	if _, err := os.Stat(notes); err != nil && note != "" {
		_ = os.WriteFile(notes, []byte("# "+p.Title+"\n\n"+note+"\n"), 0o644)
	}

	recordUse(src, project)
	_, _ = contents.Update(project)
	return dst, nil
}

// recordUse notes in the inbox copy which projects hold this paper, so the
// inbox always knows where its papers are attached.
func recordUse(inboxDir, project string) {
	pr, err := paper.LoadProvenance(inboxDir)
	if err != nil || pr == nil {
		return
	}
	target := filepath.Join(project, filepath.Base(inboxDir))
	for _, u := range pr.UsedIn {
		if u == target {
			return
		}
	}
	pr.UsedIn = append(pr.UsedIn, target)
	_ = paper.SaveProvenance(inboxDir, pr)
}

// refreshIndex rebuilds the cache from the filesystem. The index is never the
// truth, so rebuilding is always safe and always correct.
func refreshIndex() {
	ix, err := index.Load()
	if err != nil {
		return
	}
	if _, err := ix.Rebuild(); err == nil {
		_ = ix.Save()
	}
}

// hardlink links, falling back to a copy across filesystems.
func hardlink(from, to string) error {
	_ = os.Remove(to)
	if err := os.Link(from, to); err == nil {
		return nil
	}
	return copyFile(from, to)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// movePDF renames where it can and copies across filesystems: staging lives in
// /tmp, which is often a different mount.
func movePDF(from, to string) error {
	if from == to {
		return nil
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	if err := copyFile(from, to); err != nil {
		return err
	}
	return nil
}
