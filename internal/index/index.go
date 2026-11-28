// Package index keeps a searchable record of every paper and where its copies
// are.
//
// It is a cache, not a source of truth. Everything in it is derived from
// info.yaml files on disk, so deleting it loses nothing and Rebuild restores
// it. No fact may live only here.
package index

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

type Entry struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Authors     string    `json:"authors,omitempty"`
	FirstAuthor string    `json:"first_author,omitempty"`
	Year        int       `json:"year,omitempty"`
	DOI         string    `json:"doi,omitempty"`
	ArxivID     string    `json:"arxiv_id,omitempty"`
	Journal     string    `json:"journal,omitempty"`
	Tags        []string  `json:"tags,omitempty"`
	LibraryPath string    `json:"library_path,omitempty"`
	UsedIn      []string  `json:"used_in,omitempty"`
	AddedAt     time.Time `json:"added_at,omitempty"`
}

type Index struct {
	Version int              `json:"version"`
	Entries map[string]Entry `json:"entries"`
}

func New() *Index { return &Index{Version: 1, Entries: map[string]Entry{}} }

// Load reads the index, returning an empty one when it does not exist.
func Load() (*Index, error) {
	b, err := os.ReadFile(library.IndexPath())
	if os.IsNotExist(err) {
		return New(), nil
	}
	if err != nil {
		return nil, err
	}
	idx := New()
	if err := json.Unmarshal(b, idx); err != nil {
		// A corrupt cache is not a crisis: it can be rebuilt from disk.
		return New(), nil
	}
	if idx.Entries == nil {
		idx.Entries = map[string]Entry{}
	}
	return idx, nil
}

func (ix *Index) Save() error {
	path := library.IndexPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(ix, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// EntryFor builds an index entry from a record.
func EntryFor(p *paper.Paper, pr *paper.Provenance, libPath string) Entry {
	e := Entry{
		ID:          p.ID,
		Title:       p.Title,
		Authors:     p.AuthorLine(),
		FirstAuthor: p.FirstAuthor().Sortable(),
		Year:        p.Year,
		DOI:         p.DOI,
		ArxivID:     p.ArxivID,
		Journal:     p.Journal,
		Tags:        p.Tags,
		LibraryPath: libPath,
	}
	if pr != nil {
		e.UsedIn = pr.UsedIn
		e.AddedAt = pr.AddedAt
	}
	return e
}

// Upsert records or updates an entry, merging the list of projects holding a
// copy rather than replacing it.
func (ix *Index) Upsert(e Entry) {
	if e.ID == "" {
		return
	}
	if old, ok := ix.Entries[e.ID]; ok {
		e.UsedIn = mergeUnique(old.UsedIn, e.UsedIn)
		if e.AddedAt.IsZero() {
			e.AddedAt = old.AddedAt
		}
		if e.LibraryPath == "" {
			e.LibraryPath = old.LibraryPath
		}
	}
	if e.AddedAt.IsZero() {
		e.AddedAt = time.Now()
	}
	ix.Entries[e.ID] = e
}

func (ix *Index) Get(id string) (Entry, bool) {
	e, ok := ix.Entries[id]
	return e, ok
}

// FindDuplicate reports an existing entry for the same work, so that adding a
// paper you already have becomes a visible decision rather than an accident.
func (ix *Index) FindDuplicate(p *paper.Paper) (Entry, bool) {
	if p.ID != "" {
		if e, ok := ix.Entries[p.ID]; ok {
			return e, true
		}
	}
	for _, e := range ix.Entries {
		if p.DOI != "" && strings.EqualFold(e.DOI, p.DOI) {
			return e, true
		}
		if p.ArxivID != "" && e.ArxivID == p.ArxivID {
			return e, true
		}
	}
	return Entry{}, false
}

// All returns entries sorted newest first.
func (ix *Index) All() []Entry {
	out := make([]Entry, 0, len(ix.Entries))
	for _, e := range ix.Entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].AddedAt.After(out[j].AddedAt) })
	return out
}

// Search matches all query terms against title, authors, journal and tags.
func (ix *Index) Search(query string) []Entry {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return ix.All()
	}
	var out []Entry
	for _, e := range ix.All() {
		hay := strings.ToLower(strings.Join([]string{
			e.Title, e.Authors, e.Journal, strings.Join(e.Tags, " "), e.DOI, e.ArxivID,
		}, " "))
		if matchesAll(hay, terms) {
			out = append(out, e)
		}
	}
	return out
}

func matchesAll(hay string, terms []string) bool {
	for _, t := range terms {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// Rebuild reconstructs the index by walking the library. This is what makes the
// cache disposable.
func (ix *Index) Rebuild() (int, error) {
	root := library.Root()
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}

	fresh := map[string]Entry{}
	n := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		p, err := paper.LoadInfo(dir)
		if err != nil {
			continue
		}
		pr, _ := paper.LoadProvenance(dir)
		ent := EntryFor(p, pr, dir)
		if ent.ID == "" {
			ent.ID = "path:" + e.Name()
		}
		fresh[ent.ID] = ent
		n++
	}
	ix.Entries = fresh
	return n, nil
}

func mergeUnique(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
