package cli

import (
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
		Emit:     render,
		Activity: func() { last.Store(time.Now().UnixNano()) },
	}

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
func fileCapture(c connector.Capture) error {
	defer os.Remove(c.PDF)

	dir, existed, err := storeInLibrary(c.Paper, c.PDF, "connector", c.Paper.URL)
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
