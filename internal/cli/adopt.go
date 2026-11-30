package cli

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// Adoption: a project is portable. Its literature_survey shelf holds real
// files (the hardlinks are ordinary files to git), so a pushed project
// carries its papers with it. Run fetchpaper anywhere in a clone — yours on a
// new machine, or a colleague's — and every paper on its shelves joins your
// library, tags and all, and the clone becomes one of your projects.
//
// The library gets its own name for each file, so deleting the clone later
// removes the project and nothing else: the papers stay in your library.
//
// Nothing in the clone changes. A file is relinked to the library's copy only
// when the two are byte for byte the same, which leaves the working tree as
// git sees it untouched. A paper you already have keeps your record: tags
// are yours, and a colleague's do not merge into them.

type adoptReport struct {
	Added  int // papers new to the library
	Joined int // papers already there, now recorded as used here
}

func (r adoptReport) any() bool { return r.Added+r.Joined > 0 }

// sharedFiles are the files a project copy shares with the library.
var sharedFiles = []string{paper.PDFFile, paper.FulltextFile, paper.InfoFile, paper.BibFile}

// adoptHere adopts the shelves of the project you are standing in, or, at the
// top of a git repository, every shelf in it.
func adoptHere(cwd string) (adoptReport, error) {
	var rep adoptReport
	shelves := findShelves(cwd)
	if len(shelves) == 0 {
		return rep, nil
	}
	ix, err := index.Load()
	if err != nil {
		return rep, err
	}
	for _, shelf := range shelves {
		adoptShelf(shelf, ix, &rep)
	}
	if rep.any() {
		refreshIndex()
	}
	return rep, nil
}

// findShelves looks for literature_survey directories: the one belonging to
// the directory you are in, or, at a repository's top, any within a few
// levels of it (a thesis keeps one per chapter).
func findShelves(cwd string) []string {
	if s := shelfOf(cwd); isDir(s) {
		return []string{s}
	}
	if !exists(filepath.Join(cwd, ".git")) {
		return nil
	}
	var out []string
	root := filepath.Clean(cwd)
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "vendor") {
			return filepath.SkipDir
		}
		if d.Name() == litDir {
			out = append(out, p)
			return filepath.SkipDir
		}
		if strings.Count(strings.TrimPrefix(p, root), string(filepath.Separator)) >= 4 {
			return filepath.SkipDir
		}
		return nil
	})
	return out
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func adoptShelf(shelf string, ix *index.Index, rep *adoptReport) {
	ents, err := os.ReadDir(shelf)
	if err != nil {
		return
	}
	for _, d := range ents {
		copyDir := filepath.Join(shelf, d.Name())
		if !d.IsDir() || !paper.IsPaperDir(copyDir) {
			continue
		}
		p, err := paper.LoadInfo(copyDir)
		if err != nil || p.Title == "" {
			continue
		}
		libDir, known := libraryCopyOf(p, copyDir, ix)
		if !known {
			if !importPaper(copyDir, libDir, p, ix) {
				continue
			}
			rep.Added++
		} else {
			relink(libDir, copyDir)
			if recordedUse(libDir, copyDir) {
				continue // already one of yours, nothing to do
			}
			rep.Joined++
		}
		recordUse(libDir, copyDir)
	}
}

// libraryCopyOf finds the paper in the library, or picks the directory a
// new copy would take.
func libraryCopyOf(p *paper.Paper, copyDir string, ix *index.Index) (string, bool) {
	if e, ok := ix.FindDuplicate(p); ok {
		return e.LibraryPath, true
	}
	dir := filepath.Join(library.Root(), p.DirName())
	if paper.IsPaperDir(dir) {
		// The same name: the same paper if the record is literally shared or
		// the titles agree; otherwise a different paper wants a new name.
		if fi, err := os.Stat(filepath.Join(copyDir, paper.InfoFile)); err == nil && sameFile(filepath.Join(dir, paper.InfoFile), fi) {
			return dir, true
		}
		if q, err := paper.LoadInfo(dir); err == nil && strings.EqualFold(titleKey(q.Title), titleKey(p.Title)) {
			return dir, true
		}
		for i := 2; ; i++ {
			alt := dir + "_" + strconv.Itoa(i)
			if !paper.IsPaperDir(alt) {
				return alt, false
			}
		}
	}
	return dir, false
}

// importPaper gives the library its own name for each of the project's
// files: a hardlink where the two share a filesystem, a copy otherwise.
func importPaper(copyDir, libDir string, p *paper.Paper, ix *index.Index) bool {
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		return false
	}
	for _, name := range append(append([]string{}, sharedFiles...), "citations.json") {
		from := filepath.Join(copyDir, name)
		if !isFile(from) {
			continue
		}
		if err := hardlink(from, filepath.Join(libDir, name)); err != nil {
			os.RemoveAll(libDir)
			return false
		}
	}

	prov := &paper.Provenance{SchemaVersion: 1, MetadataFrom: "a project's record", Confidence: paper.High}
	if theirs, err := paper.LoadProvenance(copyDir); err == nil && theirs != nil {
		prov.MetadataFrom = theirs.MetadataFrom
		prov.Confidence = theirs.Confidence
		prov.FulltextFrom = theirs.FulltextFrom
		prov.SourceURL = theirs.SourceURL
		prov.ContentHash = theirs.ContentHash
	}
	prov.MetadataFrom = strings.TrimSpace(prov.MetadataFrom + "; adopted from " + tildeHome(projectOf(copyDir)))
	prov.AddedAt = time.Now().UTC()
	if err := paper.SaveProvenance(libDir, prov); err != nil {
		os.RemoveAll(libDir)
		return false
	}
	ix.Upsert(index.EntryFor(p, prov, libDir)) // a second shelf with it finds it
	return true
}

// relink points the project's files at the library's where they are
// identical, so the clone stops taking the space twice and later edits to
// the record reach it. A file that differs is the project's own and stays.
// A file the library lacks (say, the PDF) is taken from the project.
func relink(libDir, copyDir string) {
	for _, name := range sharedFiles {
		lib, cp := filepath.Join(libDir, name), filepath.Join(copyDir, name)
		cfi, err := os.Stat(cp)
		if err != nil {
			continue
		}
		if !isFile(lib) {
			_ = hardlink(cp, lib)
			continue
		}
		if sameFile(lib, cfi) || !sameContent(lib, cp) {
			continue
		}
		// Link beside it and rename over, so a failure (another filesystem)
		// leaves the project's file exactly as it was.
		tmp := cp + ".fetchpaper-link"
		if os.Link(lib, tmp) != nil {
			os.Remove(tmp)
			continue
		}
		if os.Rename(tmp, cp) != nil {
			os.Remove(tmp)
		}
	}
}

// recordedUse reports whether the library already lists this copy.
func recordedUse(libDir, copyDir string) bool {
	pr, err := paper.LoadProvenance(libDir)
	if err != nil || pr == nil {
		return false
	}
	for _, u := range pr.UsedIn {
		if u == copyDir {
			return true
		}
	}
	return false
}

func sameContent(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	if err != nil || fa.Size() != fb.Size() {
		return false
	}
	ra, err := os.Open(a)
	if err != nil {
		return false
	}
	defer ra.Close()
	rb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer rb.Close()
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, ea := io.ReadFull(ra, ba)
		nb, eb := io.ReadFull(rb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		if ea != nil || eb != nil {
			return (ea != nil) == (eb != nil) // both ended together
		}
	}
}
