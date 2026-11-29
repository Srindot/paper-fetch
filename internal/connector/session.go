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
type session struct {
	mu sync.Mutex

	id      string
	created time.Time

	order []string                // connector keys, in arrival order
	items map[string]*paper.Paper // connector key -> record
	pdfs  map[string]string       // connector key -> staged file

	target string
	note   string
	tags   []string

	done bool
}

func newSession(id string) *session {
	return &session{
		id:      id,
		created: time.Now(),
		items:   map[string]*paper.Paper{},
		pdfs:    map[string]string{},
	}
}

func (s *session) addItem(key string, p *paper.Paper) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, seen := s.items[key]; !seen {
		s.order = append(s.order, key)
	}
	s.items[key] = p
}

func (s *session) attach(key, staged string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.pdfs[key]; ok && old != staged {
		os.Remove(old)
	}
	s.pdfs[key] = staged
}

// revise applies an updateSession payload. Tags set here replace those the
// translator supplied: the user typed them later and more deliberately.
func (s *session) revise(target, note string, tags []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if target != "" {
		s.target = target
	}
	if note != "" {
		s.note = note
	}
	if tags != nil {
		s.tags = tags
	}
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
		if len(s.tags) > 0 {
			p.Tags = dedupe(append(append([]string{}, p.Tags...), s.tags...))
		}
		out = append(out, Capture{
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

// discard removes anything staged on disk. Safe to call more than once.
func (s *session) discard() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.pdfs {
		os.Remove(f)
	}
	s.pdfs = map[string]string{}
}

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

// expired returns sessions past their deadline and forgets them. A session
// that expires without a document is a failed capture, and the caller reports
// it rather than letting it vanish.
func (st *sessionStore) expired(now time.Time) []*session {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []*session
	for id, s := range st.m {
		if now.Sub(s.created) > st.ttl {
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
