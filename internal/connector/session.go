package connector

import (
	"os"
	"sync"
	"time"

	"github.com/srindot/paper-fetch/internal/paper"
)

// A session is one save in progress. The extractor opens it with saveItems,
// streams the document to saveAttachment, and may revise tags, note or
// destination through updateSession while the popup is still open.
//
// Nothing is written to the library until a session completes, because a capture
// without its document is a failure rather than a partial success — see
// docs/CONNECTOR.md, "No document, no save".
//
// A session outlives its filing. The popup stays open after the document
// arrives, and that is exactly when you type tags, pick a project or write a
// note; Zotero applies those edits to the saved item, and so do we. Closing
// the session at filing time silently dropped every tag typed afterwards.
type session struct {
	mu sync.Mutex
	// filing is held while the session's papers are being written, so an
	// edit from the popup that arrives mid-write waits and then applies to
	// the finished paper instead of being lost in between.
	filing sync.Mutex

	id      string
	created time.Time

	order []string                // connector keys, in arrival order
	items map[string]*paper.Paper // connector key -> record
	auto  map[string][]string     // connector key -> tags the translator supplied
	pdfs  map[string]string       // connector key -> staged file

	target string
	note   string
	tags   []string // typed in the popup; replaces earlier typed tags, never the automatic ones

	done    bool
	filed   map[string]string // connector key -> library directory
	filedAt time.Time
}

func newSession(id string) *session {
	return &session{
		id:      id,
		created: time.Now(),
		items:   map[string]*paper.Paper{},
		auto:    map[string][]string{},
		pdfs:    map[string]string{},
		filed:   map[string]string{},
	}
}

func (s *session) addItem(key string, p *paper.Paper) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, seen := s.items[key]; !seen {
		s.order = append(s.order, key)
	}
	s.items[key] = p
	s.auto[key] = append([]string{}, p.Tags...)
}

func (s *session) attach(key, staged string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.pdfs[key]; ok && old != staged {
		os.Remove(old)
	}
	s.pdfs[key] = staged
}

// revise applies an updateSession payload. The popup always sends its whole
// state, so the destination, note and typed tags it carries are the current
// truth: typed tags replace earlier typed tags (removing one in the popup
// removes it here), while the translator's own tags are kept, as Zotero does.
func (s *session) revise(target, note string, tags []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.target = target
	s.note = note
	s.tags = tags
}

// tagsFor is the full tag list of one item: automatic, then typed.
// Caller holds the lock.
func (s *session) tagsFor(key string) []string {
	return dedupe(append(append([]string{}, s.auto[key]...), s.tags...))
}

// complete returns the captures that have both a record and a document, which
// are the only ones worth filing.
func (s *session) complete() []Capture {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Capture
	for _, key := range s.order {
		staged, ok := s.pdfs[key]
		if !ok {
			continue
		}
		p := s.items[key]
		p.Tags = s.tagsFor(key)
		out = append(out, Capture{
			Key:    s.id + "/" + key,
			Paper:  p,
			PDF:    staged,
			Target: s.target,
			Note:   s.note,
		})
	}
	return out
}

// incomplete names the records that never received a document. These are the
// failures the user needs told about.
func (s *session) incomplete() []*paper.Paper {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*paper.Paper
	for _, key := range s.order {
		if _, ok := s.pdfs[key]; !ok {
			out = append(out, s.items[key])
		}
	}
	return out
}

// pendingKeys names the items still waiting for a document, as event keys.
func (s *session) pendingKeys() map[string]*paper.Paper {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]*paper.Paper{}
	for _, key := range s.order {
		if _, ok := s.pdfs[key]; !ok {
			out[s.id+"/"+key] = s.items[key]
		}
	}
	return out
}

// discard removes anything staged on disk. Safe to call more than once.
func (s *session) discard() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.pdfs {
		os.Remove(f)
	}
	s.pdfs = map[string]string{}
}

// keepFiled is how long a filed session still accepts edits from the popup.
// The popup closes itself within seconds; this only has to outlast someone
// slowly typing tags.
const keepFiled = 10 * time.Minute

type sessionStore struct {
	mu  sync.Mutex
	m   map[string]*session
	ttl time.Duration
}

func newSessionStore(ttl time.Duration) *sessionStore {
	return &sessionStore{m: map[string]*session{}, ttl: ttl}
}

func (st *sessionStore) open(id string) *session {
	st.mu.Lock()
	defer st.mu.Unlock()
	if s, ok := st.m[id]; ok {
		return s
	}
	s := newSession(id)
	st.m[id] = s
	return s
}

func (st *sessionStore) get(id string) (*session, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.m[id]
	return s, ok
}

func (st *sessionStore) close(id string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.m, id)
}

// expired returns sessions past their deadline and forgets them: an unfiled
// session after the TTL, which is a failed capture the caller reports, and a
// filed one once the popup can no longer be editing it.
func (st *sessionStore) expired(now time.Time) []*session {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []*session
	for id, s := range st.m {
		s.mu.Lock()
		gone := (!s.done && now.Sub(s.created) > st.ttl) ||
			(s.done && now.Sub(s.filedAt) > keepFiled)
		s.mu.Unlock()
		if gone {
			out = append(out, s)
			delete(st.m, id)
		}
	}
	return out
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := in[:0]
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// setTarget records the destination saveItems names, without touching what
// the popup may already have sent.
func (s *session) setTarget(target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.target = target
}
