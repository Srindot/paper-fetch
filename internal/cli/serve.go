package cli

import (
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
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
	if err := fs.Parse(args); err != nil {
		return err
	}

	ln, err := connector.Listen()
	if err != nil {
		return err
	}
	defer ln.Close()

	srv := &connector.Server{
		Staging: filepath.Join(os.TempDir(), "fetchpaper-staging"),
		Targets: projectTargets,
		Tags:    knownTags,
		File:    fileCapture,
		Emit:    render,
	}

	if *banners && !quiet {
		banner(ln.Addr().String())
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
	field("inbox", path(tildeHome(library.Root())), inboxCount())

	targets := projectTargets()
	switch len(targets) {
	case 0:
		field("targets", secondary("inbox only"), "no projects yet")
	case 1:
		field("targets", secondary("inbox"), "+ 1 project")
	default:
		field("targets", secondary("inbox"), fmt.Sprintf("+ %d projects", len(targets)))
	}

	fmt.Println()
	fmt.Printf("%s%s\n", gutter, secondary("save from the browser · ctrl-c to stop"))
	fmt.Println()
}

func inboxCount() string {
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
		where := "inbox"
		if e.Detail != "" {
			where = tildeHome(e.Detail)
		}
		line := fmt.Sprintf("%s%s %s", indent, ok(gCheck()), path(where))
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
			d := filepath.Dir(u)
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

// fileCapture writes a completed capture into the inbox, and links it into a
// project when one was chosen in the browser. It is only ever called with a
// document present.
func fileCapture(c connector.Capture) error {
	defer os.Remove(c.PDF)

	dir, existed, err := storeInInbox(c.Paper, c.PDF, "connector", c.Paper.URL)
	if err != nil {
		return err
	}
	if existed {
		// Deliberately dumb about duplicates: keep what is on disk and carry
		// on. See docs/STORAGE.md.
		if known, err := paper.LoadInfo(dir); err == nil {
			c.Paper = known
		}
	}

	if c.Target != "" {
		if _, err := linkIntoProject(dir, c.Target, c.Paper, c.Note); err != nil {
			return err
		}
	}

	refreshIndex()
	return nil
}
