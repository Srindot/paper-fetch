// Package index keeps a searchable record of every paper and where its copies
// are.
//
// It is a cache, not a source of truth. Everything in it is derived from
// info.yaml files on disk, so deleting it loses nothing and Rebuild restores
// it. No fact may live only here.
package index

import (
	"encoding/json"
	"fmt"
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
	Keywords    []string  `json:"keywords,omitempty"`
	LibraryPath string    `json:"library_path,omitempty"`
	UsedIn      []string  `json:"used_in,omitempty"`
	AddedAt     time.Time `json:"added_at,omitempty"`
	Status      string    `json:"status,omitempty"`
	Rating      int       `json:"rating,omitempty"`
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
		// A corrupt cache is not a crisis, but returning it empty was: the
		// next save wrote the emptiness back. It is a cache, so rebuild it.
		fresh := New()
		if _, rerr := fresh.Rebuild(); rerr != nil {
			return nil, fmt.Errorf("index unreadable and rebuild failed: %w", rerr)
		}
		return fresh, nil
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
	// Write beside the target and rename over it: a reader in another process
	// sees the old index or the new one, never half of either.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".index-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Update runs a read-modify-write under the lock, so two processes changing
// the index at once cannot lose each other's change.
func Update(fn func(*Index) error) error {
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	ix, err := Load()
	if err != nil {
		return err
	}
	if err := fn(ix); err != nil {
		return err
	}
	return ix.Save()
}

// Refresh rebuilds the whole cache from disk under the lock. Rebuilding is
// always correct, because nothing lives only in the index.
func Refresh() error {
	unlock, err := lock()
	if err != nil {
		return err
	}
	defer unlock()
	ix := New()
	if _, err := ix.Rebuild(); err != nil {
		return err
	}
	return ix.Save()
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
		Keywords:    p.Keywords,
		LibraryPath: libPath,
		Status:      p.Status,
		Rating:      p.Rating,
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
			e.Title, e.Authors, e.Journal, strings.Join(e.Tags, " "), strings.Join(e.Keywords, " "), e.DOI, e.ArxivID,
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
