package library

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/paper"
)

// Contents is everything that goes into a paper directory.
type Contents struct {
	Paper      *paper.Paper
	Provenance *paper.Provenance
	PDFPath    string // source file to copy in
	Fulltext   string
	BibTeX     string
	WithNotes  bool // project directories get notes; the library never does
}

// Write creates a paper directory. The layout is identical everywhere, so a
// human or a tool that has seen one directory can read them all.
func Write(dir string, c Contents) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	if c.PDFPath != "" {
		if err := copyFile(c.PDFPath, filepath.Join(dir, paper.PDFFile)); err != nil {
			return fmt.Errorf("copying pdf: %w", err)
		}
	}
	if err := paper.SaveInfo(dir, c.Paper); err != nil {
		return fmt.Errorf("writing %s: %w", paper.InfoFile, err)
	}
	if c.Provenance != nil {
		if err := paper.SaveProvenance(dir, c.Provenance); err != nil {
			return fmt.Errorf("writing %s: %w", paper.ProvenanceFile, err)
		}
	}
	if c.Fulltext != "" {
		body := fmt.Sprintf("# %s\n\n*Extracted text. Regenerable; edit notes.md instead.*\n\n%s\n",
			c.Paper.Title, c.Fulltext)
		if err := writeIfAbsent(filepath.Join(dir, paper.FulltextFile), body); err != nil {
			return err
		}
	}
	if c.BibTeX != "" {
		if err := writeIfAbsent(filepath.Join(dir, paper.BibFile), strings.TrimSpace(c.BibTeX)+"\n"); err != nil {
			return err
		}
	}
	if c.WithNotes {
		if err := writeIfAbsent(filepath.Join(dir, paper.NotesFile), notesTemplate(c.Paper)); err != nil {
			return err
		}
	}
	return nil
}

// notesTemplate is the only file you are expected to edit, so it leads with
// your own headings rather than with metadata you can read in info.yaml.
func notesTemplate(p *paper.Paper) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", p.Title)
	fmt.Fprintf(&b, "%s", p.AuthorLine())
	if p.Year > 0 {
		fmt.Fprintf(&b, " (%d)", p.Year)
	}
	b.WriteString("\n")
	if p.Journal != "" {
		fmt.Fprintf(&b, "*%s*\n", p.Journal)
	}
	if p.URL != "" {
		fmt.Fprintf(&b, "\n<%s>\n", p.URL)
	}

	b.WriteString("\n## Notes\n\n\n")
	b.WriteString("## Why it matters here\n\n\n")
	b.WriteString("## Questions\n\n\n")

	if p.Abstract != "" {
		fmt.Fprintf(&b, "---\n\n## Abstract\n\n%s\n", p.Abstract)
	}
	return b.String()
}

// writeIfAbsent never overwrites. Re-filing a paper into a project you already
// have it in must not destroy the notes you wrote there.
func writeIfAbsent(path, body string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return os.WriteFile(path, []byte(body), 0o644)
}

func copyFile(src, dst string) error {
	if abs(src) == abs(dst) {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func abs(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// UniqueDir appends a counter when a directory name is already taken by a
// different paper, so two papers can never silently merge.
func UniqueDir(parent, name string) string {
	path := filepath.Join(parent, name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	for i := 2; i < 100; i++ {
		alt := filepath.Join(parent, fmt.Sprintf("%s_%d", name, i))
		if _, err := os.Stat(alt); os.IsNotExist(err) {
			return alt
		}
	}
	return filepath.Join(parent, fmt.Sprintf("%s_%d", name, time.Now().Unix()))
}
