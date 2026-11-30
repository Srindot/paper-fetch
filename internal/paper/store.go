package paper

import (
	"bytes"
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
	perr := yaml.Unmarshal(b, &p)
	if perr != nil || len(bytes.TrimSpace(b)) == 0 {
		if prev, ok := recoverInfo(dir); ok {
			p = Paper{}
			perr = yaml.Unmarshal(prev, &p)
		} else if perr == nil {
			perr = fmt.Errorf("empty record")
		}
	}
	if perr != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(dir, InfoFile), perr)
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

// UpdateInfo makes a deliberate change to an existing record.
//
// It edits the YAML node tree rather than re-marshalling the struct, so
// comments, key order, and fields this tool does not know about all survive —
// that is what "hand edits are sacred" has to mean for a file the tool does
// change. The result is written in place rather than by rename, because the
// file is hardlinked into every project that cites the paper and a rename
// would quietly split it into separate copies.
func UpdateInfo(dir string, edit func(m *yaml.Node) error) error {
	path := filepath.Join(dir, InfoFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("%s: not a mapping", path)
	}
	if err := edit(doc.Content[0]); err != nil {
		return err
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(4)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	enc.Close()

	// Prove the new text reads back before the original is touched.
	var check Paper
	if err := yaml.Unmarshal(buf.Bytes(), &check); err != nil {
		return fmt.Errorf("refusing to write an unreadable record: %w", err)
	}

	// Writing in place leaves a moment where the file is truncated. Keep the
	// old text beside it until the new text is safely down, so a full disk or
	// a crash in that moment costs nothing: LoadInfo restores from it.
	prev := filepath.Join(dir, infoBackup)
	if err := writeSynced(prev, raw, os.O_WRONLY|os.O_CREATE|os.O_TRUNC); err != nil {
		return fmt.Errorf("keeping a copy of %s: %w", path, err)
	}
	if err := writeSynced(path, buf.Bytes(), os.O_WRONLY|os.O_TRUNC); err != nil {
		_ = writeSynced(path, raw, os.O_WRONLY|os.O_TRUNC)
		return err
	}
	return os.Remove(prev)
}

// infoBackup holds the previous info.yaml while it is being rewritten.
const infoBackup = ".info.yaml.prev"

func writeSynced(path string, b []byte, flag int) error {
	f, err := os.OpenFile(path, flag, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// recoverInfo puts back the copy UpdateInfo kept, when a rewrite was cut
// short and left info.yaml empty or broken. It writes in place so that the
// project hardlinks see the repair too.
func recoverInfo(dir string) ([]byte, bool) {
	prev, err := os.ReadFile(filepath.Join(dir, infoBackup))
	if err != nil {
		return nil, false
	}
	var p Paper
	if yaml.Unmarshal(prev, &p) != nil {
		return nil, false
	}
	if writeSynced(filepath.Join(dir, InfoFile), prev, os.O_WRONLY|os.O_TRUNC) != nil {
		return nil, false
	}
	os.Remove(filepath.Join(dir, infoBackup))
	return prev, true
}

// SetTags replaces a record's tags, leaving every other line as it was.
func SetTags(dir string, tags []string) error { return SetList(dir, "tags", tags) }

// SetKeywords replaces the publisher keywords in place.
func SetKeywords(dir string, kw []string) error { return SetList(dir, "keywords", kw) }

// SetList replaces one list field in info.yaml in place, removing the field
// when the list is empty.
func SetList(dir, key string, tags []string) error {
	return UpdateInfo(dir, func(m *yaml.Node) error {
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for _, t := range tags {
			seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: t})
		}
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value == key {
				if len(tags) == 0 {
					m.Content = append(m.Content[:i], m.Content[i+2:]...)
				} else {
					m.Content[i+1] = seq
				}
				return nil
			}
		}
		if len(tags) > 0 {
			m.Content = append(m.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, seq)
		}
		return nil
	})
}

// SetField sets one scalar field, or removes it when value is empty, leaving
// every other line of the record as it was.
func SetField(dir, key, value string) error {
	return UpdateInfo(dir, func(m *yaml.Node) error {
		for i := 0; i+1 < len(m.Content); i += 2 {
			if m.Content[i].Value != key {
				continue
			}
			if value == "" {
				m.Content = append(m.Content[:i], m.Content[i+2:]...)
			} else {
				m.Content[i+1] = &yaml.Node{Kind: yaml.ScalarNode, Value: value}
			}
			return nil
		}
		if value != "" {
			m.Content = append(m.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key},
				&yaml.Node{Kind: yaml.ScalarNode, Value: value})
		}
		return nil
	})
}
