package paper

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const (
	InfoFile       = "info.yaml"
	ProvenanceFile = "provenance.yaml"
	PDFFile        = "paper.pdf"
	FulltextFile   = "fulltext.md"
	NotesFile      = "notes.md"
	BibFile        = "ref.bib"
	FiguresDir     = "figures"

	SchemaVersion = 1
)

const infoHeader = `# Bibliographic record. Yours to edit.
#
# The tool writes this file once, when the paper is first added, and never
# rewrites it afterwards, so anything you change here is safe. Machine-managed
# state lives in provenance.yaml instead.
`

// LoadInfo reads a paper record from a directory.
func LoadInfo(dir string) (*Paper, error) {
	b, err := os.ReadFile(filepath.Join(dir, InfoFile))
	if err != nil {
		return nil, err
	}
	var p Paper
	if err := yaml.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, InfoFile), err)
	}
	return &p, nil
}

// SaveInfo writes the record, refusing to touch an existing file.
//
// This is the mechanism behind "hand edits are sacred": there is no code path
// that rewrites a record a user may have corrected. Callers that genuinely want
// to replace one must delete it first, which is a deliberate act.
func SaveInfo(dir string, p *Paper) error {
	path := filepath.Join(dir, InfoFile)
	if _, err := os.Stat(path); err == nil {
		return nil // already present; never clobber
	}
	body, err := yaml.Marshal(p)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(infoHeader), body...), 0o644)
}

// LoadProvenance reads tool-managed state. A missing file is not an error:
// a paper directory copied by hand is still a valid paper directory.
func LoadProvenance(dir string) (*Provenance, error) {
	b, err := os.ReadFile(filepath.Join(dir, ProvenanceFile))
	if os.IsNotExist(err) {
		return &Provenance{SchemaVersion: SchemaVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	var pr Provenance
	if err := yaml.Unmarshal(b, &pr); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, ProvenanceFile), err)
	}
	return &pr, nil
}

const provHeader = `# Written and rewritten by fetchpaper. Safe to delete; it can be rebuilt.
`

// SaveProvenance writes tool-managed state, replacing any previous version.
func SaveProvenance(dir string, pr *Provenance) error {
	pr.SchemaVersion = SchemaVersion
	body, err := yaml.Marshal(pr)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ProvenanceFile), append([]byte(provHeader), body...), 0o644)
}

// IsPaperDir reports whether a directory holds a paper record.
func IsPaperDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, InfoFile))
	return err == nil
}
