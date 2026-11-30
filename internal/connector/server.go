// Package connector speaks the local protocol that the Zotero Connector
// browser extension uses to talk to a desktop client, so that captures land
// here instead.
//
// We match the wire — paths, headers, field names, error strings — because
// that is what compatibility requires, and write our own implementation
// because that is what the licence requires. See docs/CONNECTOR.md.
package connector

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/paper"
)

const (
	// Addr is where the extension looks. It is not configurable on their side
	// without changing a preference, and never leaves the loopback interface
	// on ours.
	Addr = "127.0.0.1:23119"

	// Version is what we report as X-Zotero-Version. The extension treats the
	// presence of this header as proof it is talking to a real client, and
	// gates a few payload shapes on the value.
	Version = "7.0.11"

	// APIVersion is the connector protocol generation we implement.
	APIVersion = "3"

	// maxAttachment caps a single streamed document.
	maxAttachment = 512 << 20

	// maxJSON caps any metadata request body.
	maxJSON = 8 << 20
)

// Target is a destination the extension offers in its save popup. The library is
// always first, so a capture never forces a filing decision you cannot yet
// make.
type Target struct {
	ID   string // a project directory, or "" for the library alone
	Name string
}

// Capture is one complete paper: a record and the document it must have.
type Capture struct {
	Key    string // stable across the session's events: session/item
	Paper  *paper.Paper
	PDF    string // staged file, owned by the caller once File returns
	Target string
	Note   string
}

// Revision is an edit made in the popup after a paper was already filed:
// tags typed late, another project picked, a note written.
type Revision struct {
	Dir      string       // the paper in the library
	Paper    *paper.Paper // as filed
	Tags     []string     // typed in the popup now
	PrevTags []string     // typed in the popup before this edit: the change is Tags minus PrevTags, and back
	Target   string       // project directory now, or "" for the library alone
	Previous string       // project directory it was filed into
	Note     string
	PrevNote string // the note as it stood before this edit
}

// Event reports what the server is doing, for the terminal to render.
type Event struct {
	Kind   string // listening, opened, attached, filed, updated, rejected, refused
	Key    string // the item it concerns, where there is one: session/item
	Title  string
	Detail string
	Tags   []string
	Bytes  int64
	Err    error
}

const (
	EventListening = "listening"
	EventOpened    = "opened"
	EventAttached  = "attached"
	EventFiled     = "filed"
	EventUpdated   = "updated"
	EventRejected  = "rejected"
	EventRefused   = "refused"
)

// Server implements the client side of the connector protocol.
type Server struct {
	// Targets lists the destinations offered in the save popup.
	Targets func() []Target
	// Tags lists existing tags, for autocompletion in the popup.
	Tags func() []string
	// File stores a completed capture and returns its library directory. It
	// owns Capture.PDF afterwards.
	File func(Capture) (string, error)
	// Update applies an edit made in the popup after filing. Optional.
	Update func(Revision) error
	// Emit reports progress. Optional.
	Emit func(Event)

	// Staging is where documents are streamed while a session is open.
	Staging string

	// SessionTTL bounds how long a save may remain incomplete.
	SessionTTL time.Duration

	// Activity is called on every request, so a socket-activated server can
	// tell when it has been idle long enough to exit. Optional.
	Activity func()

	sessions *sessionStore
}

func (s *Server) emit(e Event) {
	if s.Emit != nil {
		s.Emit(e)
	}
}

func (s *Server) init() error {
	if s.SessionTTL == 0 {
		s.SessionTTL = 2 * time.Minute
	}
	if s.Staging == "" {
		s.Staging = filepath.Join(os.TempDir(), "fetchpaper-staging")
	}
	if err := os.MkdirAll(s.Staging, 0o700); err != nil {
		return err
	}
	s.sessions = newSessionStore(s.SessionTTL)
	return nil
}

// Handler builds the HTTP routing. Exposed so tests can drive it without a
// listener.
func (s *Server) Handler() (http.Handler, error) {
	if s.sessions == nil {
		if err := s.init(); err != nil {
			return nil, err
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/connector/", s.route)
	h := guard(mux)
	if s.Activity == nil {
		return h, nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Activity()
		h.ServeHTTP(w, r)
	}), nil
}

// Serve listens until the context's listener is closed.
func (s *Server) Serve(ln net.Listener) error {
	h, err := s.Handler()
	if err != nil {
		return err
	}
	go s.reap()
	s.emit(Event{Kind: EventListening, Detail: ln.Addr().String()})
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       10 * time.Minute, // a 512 MB upload over loopback takes seconds
		IdleTimeout:       2 * time.Minute,
	}
	return srv.Serve(ln)
}

// Listen binds the loopback address, reporting a collision with a real Zotero
// install as what it is.
func Listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", Addr)
	if err != nil {
		if isInUse(err) {
			return nil, fmt.Errorf("%s is already in use — Zotero itself is probably running", Addr)
		}
		return nil, err
	}
	return ln, nil
}

func isInUse(err error) bool {
	return strings.Contains(err.Error(), "address already in use")
}

// guard enforces the rules in docs/CONNECTOR.md, "The listener is a write
// endpoint". Any page you visit can issue requests to loopback, and this
// server writes files to disk, so its input is treated as hostile.
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Identify ourselves on every response, including errors: the
		// extension reads the absence of this header as "no client here".
		w.Header().Set("X-Zotero-Version", Version)
		w.Header().Set("X-Zotero-Connector-API-Version", APIVersion)

		if r.Method != http.MethodPost && !(r.Method == http.MethodGet && r.URL.Path == "/connector/ping") {
			httpError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED")
			return
		}
		if r.Header.Get("X-Zotero-Connector-API-Version") == "" {
			httpError(w, http.StatusBadRequest, "NOT_A_CONNECTOR_REQUEST")
			return
		}
		if o := r.Header.Get("Origin"); o != "" && !allowedOrigin(o) {
			httpError(w, http.StatusForbidden, "ORIGIN_NOT_ALLOWED")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allowedOrigin accepts the extension's own origins and nothing from the open
// web. A page that wants us to write files does not get to.
func allowedOrigin(o string) bool {
	switch {
	case strings.HasPrefix(o, "chrome-extension://"),
		strings.HasPrefix(o, "moz-extension://"),
		strings.HasPrefix(o, "safari-web-extension://"),
		o == "null":
		return true
	}
	return false
}

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	method := strings.TrimPrefix(r.URL.Path, "/connector/")
	switch method {
	case "ping":
		s.ping(w, r)
	case "getSelectedCollection":
		s.selectedCollection(w, r)
	case "saveItems":
		s.saveItems(w, r)
	case "saveAttachment":
		s.saveAttachment(w, r)
	case "updateSession":
		s.updateSession(w, r)

	// Declined deliberately. Both call sites in the extension swallow the
	// failure and fall back to repo.zotero.org, which is a better source of
	// translators than anything we could vendor and keep in sync.
	case "getTranslators", "getTranslatorCode":
		httpError(w, http.StatusNotFound, "NOT_A_TRANSLATOR_HOST")

	case "saveSnapshot", "saveSingleFile":
		// The extension falls back to snapshots when no translator matched the
		// page. We only file papers with documents, so this is a real refusal
		// — but the terminal says why, rather than leaving the browser's "an
		// error occurred" as the only clue.
		s.emit(Event{Kind: EventRejected, Title: "page snapshot",
			Detail: "no translator matched this page — only papers with a PDF are filed"})
		httpError(w, http.StatusNotImplemented, "SNAPSHOTS_NOT_SUPPORTED")

	// Harmless to answer, pointless to implement.
	case "hasAttachmentResolvers":
		writeJSON(w, http.StatusOK, false)
	case "getClientHostnames":
		writeJSON(w, http.StatusOK, []string{})
	case "delaySync", "sendToBack", "bringToFront":
		w.WriteHeader(http.StatusNoContent)

	default:
		// Never silent. An unimplemented method is named, logged, and visible
		// in the terminal, because a capture that vanishes quietly is the
		// failure mode this whole design exists to remove.
		s.emit(Event{Kind: EventRefused, Title: method,
			Detail: "the extension asked for a method we do not implement"})
		httpError(w, http.StatusNotImplemented, "METHOD_NOT_IMPLEMENTED: "+method)
	}
}

// ping answers "is a client here?" and, more importantly, declares what this
// client can do. The capability flags are load-bearing:
//
//   - supportsAttachmentUpload tells the extension to download the document
//     inside the browser and stream us the bytes. Without it the extension
//     never takes that path, which is the whole reason for this design.
//   - supportsTagsAutocomplete makes tags arrive as an array rather than a
//     comma-delimited string, so a tag containing a comma survives.
//
// translatorsHash is deliberately omitted. The extension compares it against
// its own, finds no match, asks us for translators, and — because we decline —
// falls back to repo.zotero.org, which is where we want them to come from.
func (s *Server) ping(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<!DOCTYPE html><html><body>fetchpaper is running</body></html>")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"prefs": map[string]any{
			"supportsAttachmentUpload":          true,
			"supportsTagsAutocomplete":          true,
			"downloadAssociatedFiles":           true,
			"automaticSnapshots":                false,
			"canUserAddNote":                    true,
			"googleDocsAddNoteEnabled":          false,
			"googleDocsCitationExplorerEnabled": false,
			"reportActiveURL":                   false,
		},
	})
}

// selectedCollection answers the save popup's question of where this is going
// and which tags already exist. The response shape is Zotero's.
func (s *Server) selectedCollection(w http.ResponseWriter, _ *http.Request) {
	targets := []Target{{ID: "", Name: "library"}}
	if s.Targets != nil {
		targets = append(targets, s.Targets()...)
	}

	out := []map[string]any{}
	for i, t := range targets {
		out = append(out, map[string]any{
			"id":       targetID(t.ID),
			"name":     t.Name,
			"level":    boolToInt(i > 0),
			"editable": true,
			"recent":   i == 0,
		})
	}

	tags := []string{}
	if s.Tags != nil {
		tags = s.Tags()
	}

	// filesEditable is load-bearing and easy to miss. itemSaver.js gates the
	// whole attachment path on it:
	//
	//	const response = await Zotero.Connector.callMethod("getSelectedCollection", {})
	//	if (response.filesEditable) { await this.saveAttachmentsToZotero(...) }
	//
	// Omit it and the extension saves the metadata, skips the document without
	// a word, and the capture is reaped as incomplete.
	writeJSON(w, http.StatusOK, map[string]any{
		"libraryID":       1,
		"libraryName":     "library",
		"libraryEditable": true,
		"filesEditable":   true,
		"editable":        true,
		"id":              nil,
		"name":            "library",
		"targets":         out,
		"tags":            map[string]any{"L1": tagObjects(tags)},
	})
}

// tagObjects shapes tags the way Zotero.Tags.getAll does. The popup unwraps
// them with tagArr.map(item => item.tag), so plain strings arrive as a list
// of undefined and autocomplete offers nothing.
func tagObjects(tags []string) []map[string]any {
	out := make([]map[string]any, 0, len(tags))
	for _, t := range tags {
		out = append(out, map[string]any{"tag": t, "type": 0})
	}
	return out
}

func targetID(dir string) string {
	if dir == "" {
		return "L1"
	}
	return "C" + dir
}

// targetDir turns a popup destination back into a directory. Only the
// destinations we offered are accepted: anything else could make us link files
// into, and later remove them from, an arbitrary path. An unknown one saves to
// the library alone.
func (s *Server) targetDir(id string) string {
	if id == "" || id == "L1" || !strings.HasPrefix(id, "C") || s.Targets == nil {
		return ""
	}
	dir := strings.TrimPrefix(id, "C")
	for _, t := range s.Targets() {
		if t.ID == dir {
			return dir
		}
	}
	return ""
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type saveItemsRequest struct {
	SessionID string `json:"sessionID"`
	URI       string `json:"uri"`
	Target    string `json:"target"`
	Items     []Item `json:"items"`
}

func (s *Server) saveItems(w http.ResponseWriter, r *http.Request) {
	var req saveItemsRequest
	if err := readJSON(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, "INVALID_JSON")
		return
	}
	if req.SessionID == "" {
		httpError(w, http.StatusBadRequest, "SESSION_ID_NOT_PROVIDED")
		return
	}

	sess := s.sessions.open(req.SessionID)
	if req.Target != "" {
		sess.setTarget(s.targetDir(req.Target))
	}

	for i, it := range req.Items {
		p := toPaper(it)
		if p.URL == "" {
			p.URL = req.URI
		}
		key := it.Key
		if key == "" {
			key = fmt.Sprintf("item-%d", i)
		}
		sess.addItem(key, p)
		s.emit(Event{Kind: EventOpened, Key: req.SessionID + "/" + key,
			Title: p.Title, Detail: displayAuthors(p), Tags: p.Tags})
	}

	writeJSON(w, http.StatusCreated, req.Items)
}

type attachmentMetadata struct {
	SessionID    string `json:"sessionID"`
	ParentItemID string `json:"parentItemID"`
	Title        string `json:"title"`
	URL          string `json:"url"`
	ContentType  string `json:"contentType"`
}

// saveAttachment receives the document itself: raw bytes in the body, with the
// routing information in an X-Metadata header. This is the half of the design
// that nothing else provides, because the extension downloads it inside the
// browser with the session and institutional access you already have.
func (s *Server) saveAttachment(w http.ResponseWriter, r *http.Request) {
	raw := r.Header.Get("X-Metadata")
	if raw == "" {
		httpError(w, http.StatusBadRequest, "METADATA_NOT_PROVIDED")
		return
	}
	var meta attachmentMetadata
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		httpError(w, http.StatusBadRequest, "METADATA_NOT_PROVIDED")
		return
	}
	sessionID := meta.SessionID
	if sessionID == "" {
		sessionID = r.URL.Query().Get("sessionID")
	}
	if sessionID == "" {
		httpError(w, http.StatusBadRequest, "SESSION_ID_NOT_PROVIDED")
		return
	}
	sess, ok := s.sessions.get(sessionID)
	if !ok {
		httpError(w, http.StatusBadRequest, "SESSION_NOT_FOUND")
		return
	}

	staged, n, err := s.stage(r.Body)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "WRITE_FAILED")
		return
	}
	if !looksLikePDF(staged) {
		os.Remove(staged)
		s.emit(Event{Kind: EventRejected, Key: sessionID + "/" + meta.ParentItemID,
			Title: decodeWord(meta.Title), Detail: "the file received was not a PDF"})
		httpError(w, http.StatusBadRequest, "NOT_A_PDF")
		return
	}

	sess.attach(meta.ParentItemID, staged)
	s.emit(Event{Kind: EventAttached, Key: sessionID + "/" + meta.ParentItemID,
		Title: decodeWord(meta.Title), Bytes: n})

	s.finish(sess)
	// Zotero answers a bare 201 with no body; match it.
	w.WriteHeader(http.StatusCreated)
}

type updateSessionRequest struct {
	SessionID string          `json:"sessionID"`
	Target    string          `json:"target"`
	Note      string          `json:"note"`
	Tags      json.RawMessage `json:"tags"`
}

func (s *Server) updateSession(w http.ResponseWriter, r *http.Request) {
	var req updateSessionRequest
	if err := readJSON(r, &req); err != nil {
		httpError(w, http.StatusBadRequest, "INVALID_JSON")
		return
	}
	if req.SessionID == "" {
		httpError(w, http.StatusBadRequest, "SESSION_ID_NOT_PROVIDED")
		return
	}
	sess, ok := s.sessions.get(req.SessionID)
	if !ok {
		httpError(w, http.StatusBadRequest, "SESSION_NOT_FOUND")
		return
	}
	sess.mu.Lock()
	previous, prevNote := sess.target, sess.note
	prevTags := append([]string{}, sess.tags...)
	sess.mu.Unlock()
	sess.revise(s.targetDir(req.Target), req.Note, parseTags(req.Tags))
	if !s.revisePast(sess, previous, prevNote, prevTags) {
		s.finish(sess)
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// parseTags accepts both shapes the extension sends: an array on recent
// versions, and a comma-delimited string on older ones. Accepting both costs
// nothing and silently losing a tag costs a paper's filing.
func parseTags(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		return dedupe(trimAll(list))
	}
	var joined string
	if err := json.Unmarshal(raw, &joined); err == nil {
		return dedupe(trimAll(strings.Split(joined, ",")))
	}
	return nil
}

func trimAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, strings.TrimSpace(v))
	}
	return out
}

// finish files every capture in the session that has both a record and a
// document, once nothing is left outstanding. The session stays open
// afterwards for edits from the popup; see revisePast.
func (s *Server) finish(sess *session) { s.file(sess, false) }

// file files what has arrived. Unless partial, it waits while any document is
// still outstanding; reap files partially when the wait has run out, so one
// missing PDF does not cost the rest of a multi-paper save.
func (s *Server) file(sess *session, partial bool) {
	sess.filing.Lock()
	defer sess.filing.Unlock()

	ready := sess.complete()
	if len(ready) == 0 {
		return
	}
	if !partial && len(sess.incomplete()) > 0 {
		// Another document is still arriving; wait for it so that tags set
		// afterwards apply to the whole save.
		return
	}

	sess.mu.Lock()
	if sess.done {
		sess.mu.Unlock()
		return
	}
	sess.done = true
	sess.filedAt = time.Now()
	sess.mu.Unlock()

	for _, c := range ready {
		if s.File == nil {
			continue
		}
		dir, err := s.File(c)
		if err != nil {
			os.Remove(c.PDF)
			s.emit(Event{Kind: EventRejected, Key: c.Key, Title: c.Paper.Title, Err: err})
			continue
		}
		sess.mu.Lock()
		sess.filed[strings.TrimPrefix(c.Key, sess.id+"/")] = dir
		sess.mu.Unlock()
		s.emit(Event{Kind: EventFiled, Key: c.Key, Title: c.Paper.Title, Detail: c.Target, Tags: c.Paper.Tags})
	}
}

// revisePast applies the popup's current state to papers the session has
// already filed, and reports whether there were any. previous is the
// destination they were filed into.
func (s *Server) revisePast(sess *session, previous, prevNote string, prevTags []string) bool {
	sess.filing.Lock() // wait out a filing in progress
	defer sess.filing.Unlock()

	sess.mu.Lock()
	if !sess.done {
		sess.mu.Unlock()
		return false
	}
	var revs []Revision
	for _, key := range sess.order {
		dir, ok := sess.filed[key]
		if !ok {
			continue
		}
		p := sess.items[key]
		revs = append(revs, Revision{
			Dir: dir, Paper: p, Tags: append([]string{}, sess.tags...), PrevTags: prevTags,
			Target: sess.target, Previous: previous, Note: sess.note, PrevNote: prevNote,
		})
	}
	sess.mu.Unlock()

	for _, r := range revs {
		if s.Update == nil {
			continue
		}
		if err := s.Update(r); err != nil {
			s.emit(Event{Kind: EventRejected, Title: r.Paper.Title,
				Detail: "could not apply your edit: " + err.Error(), Err: err})
			continue
		}
		s.emit(Event{Kind: EventUpdated, Title: r.Paper.Title, Detail: r.Target, Tags: r.Tags})
	}
	return true
}

// reap discards sessions that never received a document, and forgets filed
// ones once the popup is long closed. An unfiled one is a failed capture, and
// the user is told rather than left to discover an empty library.
func (s *Server) reap() {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for now := range t.C {
		s.reapAt(now)
	}
}

func (s *Server) reapAt(now time.Time) {
	{
		for _, sess := range s.sessions.expired(now) {
			sess.mu.Lock()
			done := sess.done
			sess.mu.Unlock()
			if !done {
				s.file(sess, true)
				for key, p := range sess.pendingKeys() {
					s.emit(Event{Kind: EventRejected, Key: key, Title: p.Title,
						Detail: "no document arrived — nothing was saved",
						Err:    errors.New("no attachment")})
				}
			}
			sess.discard()
		}
	}
}

func (s *Server) stage(body io.Reader) (string, int64, error) {
	f, err := os.CreateTemp(s.Staging, "capture-*.pdf")
	if err != nil {
		return "", 0, err
	}
	n, err := io.Copy(f, io.LimitReader(body, maxAttachment+1))
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	if err == nil && n > maxAttachment {
		// Filing the first 512 MB would look like success; it is not.
		err = fmt.Errorf("document larger than %d MB", maxAttachment>>20)
	}
	if err != nil {
		os.Remove(f.Name())
		return "", 0, err
	}
	return f.Name(), n, nil
}

// looksLikePDF checks the magic bytes. The extension can hand us a login page
// when a download silently fails, and a login page filed as a paper is exactly
// the quiet failure this design removes.
func looksLikePDF(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [5]byte
	if _, err := io.ReadFull(f, head[:]); err != nil {
		return false
	}
	return string(head[:]) == "%PDF-"
}

func displayAuthors(p *paper.Paper) string {
	if len(p.Authors) == 0 {
		return ""
	}
	return p.AuthorLine()
}

// decodeWord unwraps the RFC 2047 encoding the extension applies to attachment
// titles, so the terminal shows "Full Text PDF" rather than =?UTF-8?Q?...?=.
func decodeWord(s string) string {
	if !strings.HasPrefix(s, "=?") {
		return s
	}
	dec := new(mime.WordDecoder)
	if out, err := dec.DecodeHeader(s); err == nil {
		return out
	}
	return s
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, maxJSON)).Decode(v)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func httpError(w http.ResponseWriter, code int, reason string) {
	writeJSON(w, code, map[string]string{"error": reason})
}
