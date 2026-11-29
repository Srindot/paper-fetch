package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/srindot/paper-fetch/internal/connector"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// cmdServe runs the connector: the half of the tool that the browser talks to.
func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	banners := fs.Bool("banner", true, "print the header on start")
	idle := fs.Duration("idle", 0, "exit after this long without a request (0: never)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	// Under systemd socket activation the port is already open and handed to
	// us as fd 3: systemd holds it while we are not running and starts us on
	// the first connection. That is what lets the connector sleep between
	// captures instead of staying resident.
	ln, activated, err := activatedListener()
	if err != nil {
		return err
	}
	if !activated {
		if ln, err = connector.Listen(); err != nil {
			return err
		}
	} else if *idle == 0 {
		*idle = 5 * time.Minute
	}
	defer ln.Close()

	var last atomic.Int64
	last.Store(time.Now().UnixNano())

	srv := &connector.Server{
		Staging:  filepath.Join(os.TempDir(), "fetchpaper-staging"),
		Targets:  projectTargets,
		Tags:     knownTags,
		File:     fileCapture,
		Update:   reviseCapture,
		Emit:     func(e connector.Event) { trackPending(e); render(e) },
		Activity: func() { last.Store(time.Now().UnixNano()) },
	}

	// Markers left by a previous run describe downloads nobody is waiting
	// for any more.
	_ = os.RemoveAll(library.PendingDir())

	if *banners && !quiet {
		banner(ln.Addr().String())
		if activated {
			fmt.Printf("%s%s\n\n", gutter, dim(fmt.Sprintf("woken by systemd · sleeps after %s idle", *idle)))
		}
	}

	if *idle > 0 {
		go func() {
			for range time.Tick(15 * time.Second) {
				if time.Since(time.Unix(0, last.Load())) > *idle {
					ln.Close()
					return
				}
			}
		}()
	}

	// Leave the terminal as we found it on ctrl-c.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		fmt.Printf("\n  %s\n\n", secondary("stopped"))
		ln.Close()
		os.Exit(0)
	}()

	if err := srv.Serve(ln); err != nil && !strings.Contains(err.Error(), "use of closed") {
		return err
	}
	return nil
}

// activatedListener returns the socket systemd passed us, if it did.
func activatedListener() (net.Listener, bool, error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return nil, false, nil
	}
	if n, _ := strconv.Atoi(os.Getenv("LISTEN_FDS")); n < 1 {
		return nil, false, nil
	}
	ln, err := net.FileListener(os.NewFile(3, "fetchpaper.socket"))
	if err != nil {
		return nil, false, fmt.Errorf("systemd passed a socket we cannot use: %w", err)
	}
	return ln, true, nil
}

// ── the interface ───────────────────────────────────────────────────────────

const gutter = "  "

func banner(addr string) {
	rule := strings.Repeat(glyph("─", "-"), 56)

	fmt.Println()
	fmt.Printf("%s%s  %s  %s\n", gutter, bold("fetchpaper"), dim(gDot()), accent("connector"))
	fmt.Printf("%s%s\n", gutter, dim(rule))
	fmt.Println()

	field := func(k, v string, note string) {
		line := fmt.Sprintf("%s%s  %s", gutter, secondary(fmt.Sprintf("%-10s", k)), v)
		if note != "" {
			line += "  " + dim(note)
		}
		fmt.Println(line)
	}

	field("listening", path(addr), "")
	field("library", path(tildeHome(library.Root())), libCount())

	targets := projectTargets()
	switch len(targets) {
	case 0:
		field("targets", secondary("library only"), "no projects yet")
	case 1:
		field("targets", secondary("library"), "+ 1 project")
	default:
		field("targets", secondary("library"), fmt.Sprintf("+ %d projects", len(targets)))
	}

	fmt.Println()
	fmt.Printf("%s%s\n", gutter, secondary("save from the browser · ctrl-c to stop"))
	fmt.Println()
}

func libCount() string {
	ix, err := index.Load()
	if err != nil || len(ix.Entries) == 0 {
		return "empty"
	}
	return plural(len(ix.Entries), "paper")
}

// render paints one event. The shape is deliberately a short stanza per
// capture rather than a log line, because what matters is whether the paper
// arrived, not when.
func render(e connector.Event) {
	stamp := dim(time.Now().Format("15:04:05"))
	indent := gutter + strings.Repeat(" ", 10)

	switch e.Kind {
	case connector.EventListening:
		// The banner already said this.

	case connector.EventOpened:
		fmt.Printf("\n%s%s  %s %s\n", gutter, stamp, accent(gBullet()), bold(truncate(e.Title, 58)))
		if e.Detail != "" {
			fmt.Printf("%s%s\n", indent, secondary(truncate(e.Detail, 58)))
		}

	case connector.EventAttached:
		fmt.Printf("%s%s %s\n", indent, dim(gDot()),
			secondary(fmt.Sprintf("%s  %s", paper.PDFFile, humanBytes(e.Bytes))))

	case connector.EventFiled:
		where := "library"
		if e.Detail != "" {
			where = tildeHome(e.Detail)
		}
		line := fmt.Sprintf("%s%s %s", indent, ok(gCheck()), path(where))
		if len(e.Tags) > 0 {
			line += "  " + tagged("#"+strings.Join(e.Tags, " #"))
		}
		fmt.Println(line)

	case connector.EventUpdated:
		where := "library"
		if e.Detail != "" {
			where = tildeHome(e.Detail)
		}
		line := fmt.Sprintf("%s%s %s %s", indent, ok(gCheck()), secondary("updated"), path(where))
		if len(e.Tags) > 0 {
			line += "  " + tagged("#"+strings.Join(e.Tags, " #"))
		}
		fmt.Println(line)

	case connector.EventRejected:
		detail := e.Detail
		if detail == "" && e.Err != nil {
			detail = e.Err.Error()
		}
		fmt.Printf("%s%s %s\n", indent, bad(gWarn()), bad(detail))
		fmt.Printf("%s%s\n", indent, dim("nothing was saved"))

	case connector.EventRefused:
		fmt.Printf("\n%s%s  %s %s\n", gutter, stamp, warn(gWarn()),
			warn("unimplemented: "+e.Title))
	}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func tildeHome(p string) string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" || !strings.HasPrefix(p, h) {
		return p
	}
	return "~" + strings.TrimPrefix(p, h)
}

// ── what the browser is offered ─────────────────────────────────────────────

// projectTargets lists directories that already hold papers, most recently
// used first. It is not a filesystem browser: the point is to make the
// destination you actually use one click away.
func projectTargets() []connector.Target {
	ix, err := index.Load()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var dirs []string
	for _, e := range ix.Entries {
		for _, u := range e.UsedIn {
			d := projectOf(u)
			if d == "" || d == "." || seen[d] {
				continue
			}
			if _, err := os.Stat(d); err != nil {
				continue
			}
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	sort.Strings(dirs)

	out := make([]connector.Target, 0, len(dirs))
	for _, d := range dirs {
		out = append(out, connector.Target{ID: d, Name: projectLabel(d)})
	}
	return out
}

// projectLabel keeps the last two path elements, which is usually enough to
// tell ch3/lit_survey from ch4/lit_survey.
func projectLabel(dir string) string {
	base := filepath.Base(dir)
	parent := filepath.Base(filepath.Dir(dir))
	if parent == "" || parent == "." || parent == string(filepath.Separator) {
		return base
	}
	return parent + "/" + base
}

func knownTags() []string {
	ix, err := index.Load()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, e := range ix.Entries {
		for _, t := range e.Tags {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	return out
}

// ── storing ─────────────────────────────────────────────────────────────────

// fileCapture writes a completed capture into the library, and links it into a
// project when one was chosen in the browser. It is only ever called with a
// document present.
func fileCapture(c connector.Capture) (string, error) {
	defer os.Remove(c.PDF)

	dir, existed, err := storeInLibrary(c.Paper, c.PDF, "connector", c.Paper.URL)
	if err != nil {
		return "", err
	}
	if existed {
		// Deliberately dumb about duplicates: keep what is on disk and carry
		// on. See docs/STORAGE.md. Tags typed for this save still count.
		if known, err := paper.LoadInfo(dir); err == nil {
			if merged := applyTagChange(known.Tags, c.Paper.Tags, nil); len(merged) != len(known.Tags) {
				if paper.SetTags(dir, merged) == nil {
					known.Tags = merged
				}
			}
			c.Paper = known
		}
	}

	if c.Target != "" {
		if _, err := linkIntoProject(dir, c.Target, c.Paper, c.Note); err != nil {
			return "", err
		}
	} else if c.Note != "" {
		seedNote(dir, c.Paper.Title, "", c.Note)
	}

	refreshIndex()
	return dir, nil
}

// reviseCapture applies what was changed in the popup after the paper was
// filed: the tags, the project, the note. Zotero does the same to its saved
// item, which is why the popup stays open after the save.
func reviseCapture(r connector.Revision) error {
	defer refreshIndex()

	p, err := paper.LoadInfo(r.Dir)
	if err != nil {
		return err
	}
	// Apply what changed in the popup, not the popup's list wholesale: the
	// paper may already carry tags the popup never knew about (a paper you
	// owned before, or one tagged with t meanwhile), and those stay.
	added := minusFold(r.Tags, r.PrevTags)
	removed := minusFold(r.PrevTags, r.Tags)
	if len(added) > 0 || len(removed) > 0 {
		p.Tags = applyTagChange(p.Tags, added, removed)
		if err := paper.SetTags(r.Dir, p.Tags); err != nil {
			return err
		}
	}

	if r.Target != r.Previous {
		if r.Previous != "" {
			// Undo the attach this same save made. A copy with your own
			// notes in it is not ours to delete: it predates this save.
			copyDir := filepath.Join(shelfOf(projectRoot(r.Previous)), filepath.Base(r.Dir))
			if notesWritten(copyDir) == 0 || notesAreOnly(copyDir, p.Title, r.PrevNote) {
				if err := removeFromProject(r.Dir, copyDir); err != nil {
					return err
				}
			}
		}
		if r.Target != "" {
			if _, err := linkIntoProject(r.Dir, r.Target, p, r.Note); err != nil {
				return err
			}
		}
	}

	if r.Note != r.PrevNote {
		dir := r.Dir
		if r.Target != "" {
			dir = filepath.Join(shelfOf(projectRoot(r.Target)), filepath.Base(r.Dir))
		}
		seedNote(dir, p.Title, r.PrevNote, r.Note)
	}
	return nil
}

// applyTagChange returns have without remove, plus add, each tag once
// whatever its case, in the order first seen.
func applyTagChange(have, add, remove []string) []string {
	gone := map[string]bool{}
	for _, t := range remove {
		gone[strings.ToLower(t)] = true
	}
	var kept []string
	for _, t := range have {
		if !gone[strings.ToLower(t)] {
			kept = append(kept, t)
		}
	}
	return dedupeFold(append(kept, add...))
}

// minusFold is a without b, ignoring case.
func minusFold(a, b []string) []string {
	in := map[string]bool{}
	for _, t := range b {
		in[strings.ToLower(t)] = true
	}
	var out []string
	for _, t := range a {
		if !in[strings.ToLower(t)] {
			out = append(out, t)
		}
	}
	return out
}

// seedNote writes the note typed in the browser into notes.md, but only while
// the file still holds nothing except what the browser put there: once you
// have written in it yourself, it is yours.
func seedNote(dir, title, prev, note string) {
	f := filepath.Join(dir, paper.NotesFile)
	if _, err := os.Stat(f); err == nil && !notesAreOnly(dir, title, prev) {
		return
	}
	body := "# " + title + "\n\n"
	if note != "" {
		body += note + "\n"
	}
	_ = os.WriteFile(f, []byte(body), 0o644)
}

// notesAreOnly reports whether notes.md holds just its heading and, if given,
// the browser note.
func notesAreOnly(dir, title, note string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, paper.NotesFile))
	if err != nil {
		return false
	}
	got := strings.TrimSpace(string(raw))
	want := strings.TrimSpace("# " + title + "\n\n" + note)
	return got == want || got == strings.TrimSpace("# "+title)
}

// trackPending keeps one marker per capture whose document is still being
// downloaded by the browser, so the browser view can show it arriving.
func trackPending(e connector.Event) {
	if e.Key == "" {
		return
	}
	f := filepath.Join(library.PendingDir(), pendingName(e.Key))
	switch e.Kind {
	case connector.EventOpened:
		if err := os.MkdirAll(library.PendingDir(), 0o755); err != nil {
			return
		}
		raw, _ := json.Marshal(pendingCapture{Title: e.Title, Authors: e.Detail, Started: time.Now()})
		_ = os.WriteFile(f, raw, 0o644)
	case connector.EventAttached:
		// The document is here; what is left is our own filing, which takes
		// about a second. Say so rather than leave the bar running.
		if raw, err := os.ReadFile(f); err == nil {
			var pc pendingCapture
			if json.Unmarshal(raw, &pc) == nil {
				pc.Arrived = true
				raw, _ = json.Marshal(pc)
				_ = os.WriteFile(f, raw, 0o644)
			}
		}
	case connector.EventFiled, connector.EventRejected:
		_ = os.Remove(f)
	}
}

// pendingCapture is what one marker says. The browser reads it.
type pendingCapture struct {
	Title   string    `json:"title"`
	Authors string    `json:"authors,omitempty"`
	Started time.Time `json:"started"`
	Arrived bool      `json:"arrived,omitempty"`
}

func pendingName(key string) string {
	var b strings.Builder
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String() + ".json"
}
