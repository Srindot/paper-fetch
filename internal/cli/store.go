package cli

import (
	"fmt"
	"io"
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
	project = projectRoot(project)
	shelf := shelfOf(project)
	dst := filepath.Join(shelf, p.DirName())
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}

	// Everything that describes the paper is shared: one inode, a name in the
	// inbox and a name in each project. Edit the record or retag the paper
	// anywhere and every project sees it, because there is only one of it.
	// notes.md and provenance.yaml are the project's own.
	for _, name := range []string{paper.PDFFile, paper.FulltextFile, paper.InfoFile, paper.BibFile} {
		from := filepath.Join(src, name)
		to := filepath.Join(dst, name)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		if fi, err := os.Stat(to); err == nil && !sameFile(from, fi) && name != paper.PDFFile && name != paper.FulltextFile {
			continue // a project copy filed before records were shared: leave it
		}
		if err := hardlink(from, to); err != nil {
			return "", err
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
	// notes.md is always there to write in. A note typed in the browser goes
	// in first: it is why you saved the paper, written at the one moment you
	// still remembered.
	notes := filepath.Join(dst, paper.NotesFile)
	if _, err := os.Stat(notes); err != nil {
		body := "# " + p.Title + "\n\n"
		if note != "" {
			body += note + "\n"
		}
		_ = os.WriteFile(notes, []byte(body), 0o644)
	}

	recordUse(src, dst)
	_, _ = contents.Update(shelf)
	return dst, nil
}

// recordUse notes in the inbox copy which project copies exist, so the inbox
// always knows where its papers are attached.
func recordUse(inboxDir, target string) {
	pr, err := paper.LoadProvenance(inboxDir)
	if err != nil || pr == nil {
		return
	}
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
	_ = index.Refresh()
}

func sameFile(path string, fi os.FileInfo) bool {
	other, err := os.Stat(path)
	return err == nil && os.SameFile(other, fi)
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

// removeFromProject takes one project's copy of a paper away. The inbox copy
// is untouched, and so is every other project.
func removeFromProject(inboxDir, copyDir string) error {
	shelf, name := filepath.Dir(copyDir), filepath.Base(copyDir)
	if err := os.RemoveAll(copyDir); err != nil {
		return err
	}
	if inboxDir != "" {
		if pr, err := paper.LoadProvenance(inboxDir); err == nil && pr != nil {
			kept := pr.UsedIn[:0]
			for _, u := range pr.UsedIn {
				if u != copyDir {
					kept = append(kept, u)
				}
			}
			pr.UsedIn = kept
			_ = paper.SaveProvenance(inboxDir, pr)
		}
	}
	_, _ = contents.Remove(shelf, name)
	refreshIndex()
	return nil
}

// notesWritten counts the lines of notes.md that are yours rather than the
// heading the tool seeded it with, so a removal can say what it would lose.
func notesWritten(copyDir string) int {
	raw, err := os.ReadFile(filepath.Join(copyDir, paper.NotesFile))
	if err != nil {
		return 0
	}
	n := 0
	for i, l := range strings.Split(string(raw), "\n") {
		if t := strings.TrimSpace(l); t != "" && !(i == 0 && strings.HasPrefix(t, "# ")) {
			n++
		}
	}
	return n
}
