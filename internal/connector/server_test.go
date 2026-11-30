package connector

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// harness builds a server whose captures are collected rather than filed.
type harness struct {
	t       *testing.T
	h       http.Handler
	srv     *Server
	filed   []Capture
	revised []Revision
	events  []Event
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	hs := &harness{t: t}
	s := &Server{
		Staging: t.TempDir(),
		Targets: func() []Target {
			return []Target{{ID: "/home/u/thesis/ch3", Name: "ch3"}}
		},
		Tags: func() []string { return []string{"vision", "control"} },
		File: func(c Capture) (string, error) {
			hs.filed = append(hs.filed, c)
			return "/library/" + c.Paper.Title, nil
		},
		Update: func(r Revision) error {
			hs.revised = append(hs.revised, r)
			return nil
		},
		Emit: func(e Event) { hs.events = append(hs.events, e) },
	}
	h, err := s.Handler()
	if err != nil {
		t.Fatal(err)
	}
	hs.h, hs.srv = h, s
	return hs
}

func (hs *harness) post(path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	hs.t.Helper()
	var buf bytes.Buffer
	switch v := body.(type) {
	case nil:
	case []byte:
		buf.Write(v)
	default:
		if err := json.NewEncoder(&buf).Encode(v); err != nil {
			hs.t.Fatal(err)
		}
	}
	r := httptest.NewRequest(http.MethodPost, path, &buf)
	r.Header.Set("X-Zotero-Connector-API-Version", APIVersion)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	hs.h.ServeHTTP(w, r)
	return w
}

const pdfBytes = "%PDF-1.4\nfake document body\n%%EOF\n"

func TestPingIdentifiesUsAsAClient(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/ping", map[string]any{}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200", w.Code)
	}
	// The extension treats a missing X-Zotero-Version as "no client here".
	if got := w.Header().Get("X-Zotero-Version"); got != Version {
		t.Errorf("X-Zotero-Version = %q, want %q", got, Version)
	}
}

func TestVersionHeaderIsSetOnErrorsToo(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/doesNotExist", map[string]any{}, nil)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("code = %d, want 501", w.Code)
	}
	if w.Header().Get("X-Zotero-Version") == "" {
		t.Error("error responses must still identify the client")
	}
	if !strings.Contains(w.Body.String(), "doesNotExist") {
		t.Errorf("the refusal must name the method, got %s", w.Body.String())
	}
}

func TestRequestWithoutConnectorHeaderIsRejected(t *testing.T) {
	hs := newHarness(t)
	r := httptest.NewRequest(http.MethodPost, "/connector/ping", nil)
	w := httptest.NewRecorder()
	hs.h.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400", w.Code)
	}
}

func TestWebPageOriginIsRejected(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/ping", map[string]any{}, map[string]string{
		"Origin": "https://evil.example",
	})
	if w.Code != http.StatusForbidden {
		t.Fatalf("code = %d, want 403 — any page can reach loopback", w.Code)
	}
}

func TestExtensionOriginIsAccepted(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/ping", map[string]any{}, map[string]string{
		"Origin": "chrome-extension://ekhagklcjbdpajgpjgmbionohlpdbjgc",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("code = %d, want 200", w.Code)
	}
}

func TestGetMethodIsRejectedExceptOnPing(t *testing.T) {
	hs := newHarness(t)

	r := httptest.NewRequest(http.MethodGet, "/connector/saveItems", nil)
	r.Header.Set("X-Zotero-Connector-API-Version", APIVersion)
	w := httptest.NewRecorder()
	hs.h.ServeHTTP(w, r)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("saveItems GET: code = %d, want 405", w.Code)
	}

	// ping answers GET so a human can check in a browser.
	r = httptest.NewRequest(http.MethodGet, "/connector/ping", nil)
	r.Header.Set("X-Zotero-Connector-API-Version", APIVersion)
	w = httptest.NewRecorder()
	hs.h.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("ping GET: code = %d, want 200", w.Code)
	}
}

// The extension only downloads documents in the browser and streams them to us
// when the client says it can take them. Without this flag the entire design
// is inert, and the symptom is a page snapshot instead of a paper.
func TestPingDeclaresAttachmentUpload(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/ping", map[string]any{}, nil)
	var got struct {
		Prefs map[string]any `json:"prefs"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"supportsAttachmentUpload", "supportsTagsAutocomplete"} {
		if got.Prefs[flag] != true {
			t.Errorf("prefs[%s] = %v, want true", flag, got.Prefs[flag])
		}
	}
	if _, present := got.Prefs["translatorsHash"]; present {
		t.Error("translatorsHash must be absent so the extension refreshes from repo.zotero.org")
	}
}

func TestSnapshotIsRefusedInWords(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/saveSnapshot", map[string]any{"url": "https://example.com"}, nil)
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("code = %d, want 501", w.Code)
	}
	var sawReason bool
	for _, e := range hs.events {
		if e.Kind == EventRejected && strings.Contains(e.Detail, "no translator matched") {
			sawReason = true
		}
	}
	if !sawReason {
		t.Error("the terminal must explain why, not just fail")
	}
}

func TestSelectedCollectionOffersLibraryFirst(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/getSelectedCollection", map[string]any{}, nil)
	var got struct {
		Targets []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"targets"`
		Tags          map[string][]map[string]any `json:"tags"`
		FilesEditable bool                        `json:"filesEditable"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	// itemSaver.js skips the whole attachment path unless this is true, and
	// says nothing when it does. Metadata arrives, the document never does.
	if !got.FilesEditable {
		t.Error("filesEditable must be true or no document is ever uploaded")
	}
	if len(got.Targets) != 2 {
		t.Fatalf("targets = %d, want 2", len(got.Targets))
	}
	if got.Targets[0].Name != "library" {
		t.Errorf("first target = %q, want library: capture must never force a filing decision",
			got.Targets[0].Name)
	}
	if got.Targets[1].Name != "ch3" {
		t.Errorf("second target = %q, want ch3", got.Targets[1].Name)
	}
	if len(got.Tags["L1"]) != 2 {
		t.Fatalf("tags = %v, want the library's tags for autocompletion", got.Tags)
	}
	// The popup reads item.tag; a bare string autocompletes nothing.
	if got.Tags["L1"][0]["tag"] != "vision" {
		t.Errorf("tags[0] = %v, want {tag: vision}", got.Tags["L1"][0])
	}
}

func TestTranslatorRequestsAreDeclined(t *testing.T) {
	hs := newHarness(t)
	for _, m := range []string{"getTranslators", "getTranslatorCode"} {
		w := hs.post("/connector/"+m, map[string]any{}, nil)
		// Declining makes the extension fall back to repo.zotero.org, which is
		// a better translator source than anything we could vendor.
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: code = %d, want 404", m, w.Code)
		}
	}
}

func saveOneItem(t *testing.T, hs *harness, sessionID string) {
	t.Helper()
	w := hs.post("/connector/saveItems", map[string]any{
		"sessionID": sessionID,
		"uri":       "https://ntrs.nasa.gov/citations/19930090882",
		"items": []map[string]any{{
			"id":       "item-a",
			"itemType": "report",
			"title":    "Autogenous welding in airplane construction",
			"creators": []map[string]any{
				{"firstName": "Ludwig", "lastName": "Kuchel", "creatorType": "author"},
			},
			"date":         "1929",
			"abstractNote": "Methods of testing welded joints.",
			"publisher":    "NACA",
			"tags":         []map[string]any{{"tag": "aerodynamics"}},
		}},
	}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("saveItems code = %d, want 201", w.Code)
	}
}

// attach reproduces exactly what itemSaver_background.js sends:
//
//	queryString: `sessionID=${sessionID}`
//	headers: { "Content-Type": mimeType, "X-Metadata": {id, url, contentType,
//	           parentItemID, title} }
//	body:    the raw ArrayBuffer
//
// Note what is NOT there: the session id never appears in X-Metadata. An
// earlier version of this test invented that shape and passed against a server
// that only understood the invention.
func attach(t *testing.T, hs *harness, sessionID, parent, body string) *httptest.ResponseRecorder {
	t.Helper()
	meta, _ := json.Marshal(map[string]string{
		"id":           "att1",
		"url":          "https://example.org/paper.pdf",
		"contentType":  "application/pdf",
		"parentItemID": parent,
		"title":        "=?UTF-8?Q?Full_Text_PDF?=",
	})
	return hs.post("/connector/saveAttachment?sessionID="+sessionID, []byte(body), map[string]string{
		"Content-Type": "application/pdf",
		"X-Metadata":   string(meta),
	})
}

func TestAttachmentTitleIsDecoded(t *testing.T) {
	if got := decodeWord("=?UTF-8?Q?Full_Text_PDF?="); got != "Full Text PDF" {
		t.Errorf("decodeWord = %q, want %q", got, "Full Text PDF")
	}
	if got := decodeWord("plain title"); got != "plain title" {
		t.Errorf("decodeWord mangled an unencoded title: %q", got)
	}
}

func TestCompleteCaptureIsFiled(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s1")
	if len(hs.filed) != 0 {
		t.Fatal("nothing may be filed before the document arrives")
	}

	w := attach(t, hs, "s1", "item-a", pdfBytes)
	if w.Code != http.StatusCreated {
		t.Fatalf("saveAttachment code = %d, want 201", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Errorf("Zotero answers a bare 201; we sent a body: %q", w.Body.String())
	}

	if len(hs.filed) != 1 {
		t.Fatalf("filed = %d, want 1", len(hs.filed))
	}
	c := hs.filed[0]
	if c.Paper.Title != "Autogenous welding in airplane construction" {
		t.Errorf("title = %q", c.Paper.Title)
	}
	if c.Paper.Year != 1929 {
		t.Errorf("year = %d, want 1929", c.Paper.Year)
	}
	if len(c.Paper.Authors) != 1 || c.Paper.Authors[0].Family != "Kuchel" {
		t.Errorf("authors = %+v", c.Paper.Authors)
	}
	if c.Paper.ItemType != "report" {
		t.Errorf("itemType = %q, want it stored verbatim", c.Paper.ItemType)
	}
	if b, err := os.ReadFile(c.PDF); err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) {
		t.Errorf("staged document not readable as a PDF: %v", err)
	}
}

func TestCaptureWithoutDocumentIsNeverFiled(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s2")
	// Tags arriving later must not be mistaken for completion.
	hs.post("/connector/updateSession", map[string]any{
		"sessionID": "s2", "tags": []string{"vision"},
	}, nil)
	if len(hs.filed) != 0 {
		t.Fatal("metadata without a document is a failed capture, not a partial one")
	}
}

func TestNonPDFIsRejected(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s3")
	w := attach(t, hs, "s3", "item-a", "<html><body>Please sign in</body></html>")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("code = %d, want 400 — a login page is not a paper", w.Code)
	}
	if len(hs.filed) != 0 {
		t.Fatal("a non-PDF must not be filed")
	}
}

func TestAttachmentNeedsMetadataAndSession(t *testing.T) {
	hs := newHarness(t)

	w := hs.post("/connector/saveAttachment", []byte(pdfBytes), nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "METADATA_NOT_PROVIDED") {
		t.Errorf("missing X-Metadata: code=%d body=%s", w.Code, w.Body.String())
	}

	w = attach(t, hs, "nosuch", "item-a", pdfBytes)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "SESSION_NOT_FOUND") {
		t.Errorf("unknown session: code=%d body=%s", w.Code, w.Body.String())
	}
}

func TestTagsArriveAsArrayOrCommaString(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
		want []string
	}{
		{"array", `["vision","control"]`, []string{"vision", "control"}},
		{"legacy string", `"vision, control"`, []string{"vision", "control"}},
		{"absent", ``, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseTags([]byte(tc.raw))
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestTagsFromThePopupReachTheCapture(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s4")
	hs.post("/connector/updateSession", map[string]any{
		"sessionID": "s4",
		"target":    "C/home/u/thesis/ch3",
		"note":      "cited for the welding failure modes",
		"tags":      []string{"welding"},
	}, nil)
	attach(t, hs, "s4", "item-a", pdfBytes)

	if len(hs.filed) != 1 {
		t.Fatalf("filed = %d, want 1", len(hs.filed))
	}
	c := hs.filed[0]
	if c.Target != "/home/u/thesis/ch3" {
		t.Errorf("target = %q", c.Target)
	}
	if c.Note == "" {
		t.Error("the note typed in the popup should survive")
	}
	// Your tags are what you typed; the page's own go to keywords.
	if len(c.Paper.Tags) != 1 || c.Paper.Tags[0] != "welding" {
		t.Errorf("tags = %v, want only what was typed", c.Paper.Tags)
	}
	if !contains(c.Paper.Keywords, "aerodynamics") || contains(c.Paper.Tags, "aerodynamics") {
		t.Errorf("keywords = %v, tags = %v: the translator's tags are keywords", c.Paper.Keywords, c.Paper.Tags)
	}
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func TestArxivIDIsReadFromArxivsOwnDOI(t *testing.T) {
	p := toPaper(Item{ItemType: "preprint", Title: "Introduction to Reinforcement Learning",
		DOI: "10.48550/arXiv.2408.07712"})
	if p.ArxivID != "2408.07712" {
		t.Errorf("arxiv id = %q, want 2408.07712", p.ArxivID)
	}
}

// The popup stays open after the document lands, and that is when tags get
// typed. They must reach the paper already on disk, not vanish with a closed
// session.
func TestTagsTypedAfterFilingAreApplied(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s5")
	attach(t, hs, "s5", "item-a", pdfBytes)
	if len(hs.filed) != 1 {
		t.Fatalf("filed = %d, want 1", len(hs.filed))
	}

	w := hs.post("/connector/updateSession", map[string]any{
		"sessionID": "s5", "target": "L1", "note": "", "tags": []string{"welding", "history"},
	}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("updateSession after filing: code = %d %s", w.Code, w.Body.String())
	}
	if len(hs.filed) != 1 {
		t.Fatal("an edit must not file the paper a second time")
	}
	if len(hs.revised) != 1 {
		t.Fatalf("revised = %d, want 1", len(hs.revised))
	}
	r := hs.revised[0]
	if r.Dir != "/library/Autogenous welding in airplane construction" {
		t.Errorf("dir = %q", r.Dir)
	}
	if len(r.Tags) != 2 || len(r.PrevTags) != 0 {
		t.Errorf("revision tags %v prev %v, want [welding history] from []", r.Tags, r.PrevTags)
	}
	if contains(r.Tags, "aerodynamics") {
		t.Errorf("the page's keyword leaked into your tags: %v", r.Tags)
	}

	// Removing a typed tag in the popup: the revision says what it was before.
	hs.post("/connector/updateSession", map[string]any{
		"sessionID": "s5", "target": "L1", "note": "", "tags": []string{"history"},
	}, nil)
	last := hs.revised[len(hs.revised)-1]
	if strings.Join(last.Tags, ",") != "history" || strings.Join(last.PrevTags, ",") != "welding,history" {
		t.Errorf("after removing one: tags %v prev %v", last.Tags, last.PrevTags)
	}
}

func TestProjectPickedAfterFilingIsApplied(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s6")
	attach(t, hs, "s6", "item-a", pdfBytes)
	hs.post("/connector/updateSession", map[string]any{
		"sessionID": "s6", "target": "C/home/u/thesis/ch3", "note": "why", "tags": []string{},
	}, nil)
	if len(hs.revised) != 1 {
		t.Fatalf("revised = %d, want 1", len(hs.revised))
	}
	r := hs.revised[0]
	if r.Target != "/home/u/thesis/ch3" || r.Previous != "" || r.Note != "why" {
		t.Errorf("revision = %+v", r)
	}

	// And back to the library alone.
	hs.post("/connector/updateSession", map[string]any{
		"sessionID": "s6", "target": "L1", "note": "why", "tags": []string{},
	}, nil)
	r = hs.revised[1]
	if r.Target != "" || r.Previous != "/home/u/thesis/ch3" {
		t.Errorf("moving back: target %q previous %q", r.Target, r.Previous)
	}
}

func TestEventsCarryAStableKey(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s7")
	attach(t, hs, "s7", "item-a", pdfBytes)
	var opened, filed string
	for _, e := range hs.events {
		switch e.Kind {
		case EventOpened:
			opened = e.Key
		case EventFiled:
			filed = e.Key
		}
	}
	if opened == "" || opened != filed {
		t.Errorf("opened key %q, filed key %q: the browser pairs them to show a download", opened, filed)
	}
}

func TestTimedOutSaveStillFilesTheDocumentsThatArrived(t *testing.T) {
	hs := newHarness(t)
	w := hs.post("/connector/saveItems", map[string]any{
		"sessionID": "multi",
		"items": []map[string]any{
			{"id": "a", "itemType": "journalArticle", "title": "Has a PDF"},
			{"id": "b", "itemType": "journalArticle", "title": "Paywalled"},
		},
	}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("saveItems code = %d", w.Code)
	}
	attach(t, hs, "multi", "a", pdfBytes)
	if len(hs.filed) != 0 {
		t.Fatal("filed before the other document had its chance")
	}

	hs.srv.reapAt(time.Now().Add(24 * time.Hour))
	if len(hs.filed) != 1 || hs.filed[0].Paper.Title != "Has a PDF" {
		t.Fatalf("filed = %+v, want the paper whose PDF arrived", hs.filed)
	}
	var rejected []string
	for _, e := range hs.events {
		if e.Kind == EventRejected {
			rejected = append(rejected, e.Title)
		}
	}
	if len(rejected) != 1 || rejected[0] != "Paywalled" {
		t.Errorf("rejected = %v, want only the paper with no PDF", rejected)
	}
}

func TestOnlyOfferedDestinationsAreAccepted(t *testing.T) {
	hs := newHarness(t)
	saveOneItem(t, hs, "s8")
	attach(t, hs, "s8", "item-a", pdfBytes)
	for _, target := range []string{"C/etc", "C../../tmp", "Cfoo", "/home/u/thesis/ch3"} {
		hs.post("/connector/updateSession", map[string]any{
			"sessionID": "s8", "target": target, "tags": []string{"x"},
		}, nil)
	}
	for _, r := range hs.revised {
		if r.Target != "" {
			t.Errorf("an unoffered destination got through: %q", r.Target)
		}
	}
}
