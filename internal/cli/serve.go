package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/srindot/paper-fetch/internal/bib"
	"github.com/srindot/paper-fetch/internal/connector"
	"github.com/srindot/paper-fetch/internal/contents"
	"github.com/srindot/paper-fetch/internal/extract"
	"github.com/srindot/paper-fetch/internal/fetch"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// cmdServe runs the connector: the half of the tool that the browser talks to.
func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	quiet := fs.Bool("q", false, "only report captures, not the banner")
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

	if !*quiet {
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
	if len(ix.Entries) == 1 {
		return "1 paper"
	}
	return fmt.Sprintf("%d papers", len(ix.Entries))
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
// project when one was chosen. It is only ever called with a document present.
func fileCapture(c connector.Capture) error {
	defer os.Remove(c.PDF)

	if c.Paper.Title == "" {
		return fmt.Errorf("the translator returned no title")
	}

	dir := filepath.Join(library.Root(), c.Paper.DirName())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	pdf := filepath.Join(dir, paper.PDFFile)
	if err := movePDF(c.PDF, pdf); err != nil {
		return err
	}

	// A paper with neither a DOI nor an arXiv id still needs a stable identity,
	// and the document itself is the only thing that can supply one.
	hash, _ := fetch.Hash(pdf)
	if c.Paper.ID == "" && hash != "" {
		c.Paper.ID = "sha256:" + hash[:16]
	}

	if text, err := extract.Fulltext(pdf); err == nil && text != "" {
		_ = os.WriteFile(filepath.Join(dir, paper.FulltextFile), []byte(extract.Clean(text)), 0o644)
	}

	if err := paper.SaveInfo(dir, c.Paper); err != nil {
		return err
	}

	entry, from := bib.For(c.Paper)
	_ = os.WriteFile(filepath.Join(dir, paper.BibFile), []byte(entry), 0o644)

	pr := &paper.Provenance{
		SchemaVersion: 1,
		MetadataFrom:  "connector",
		Confidence:    paper.High,
		FulltextFrom:  "pdftotext",
		SourceURL:     c.Paper.URL,
		ContentHash:   hash,
		AddedAt:       time.Now().UTC(),
	}
	if from != "" {
		pr.MetadataFrom = "connector, bibtex from " + from
	}
	if err := paper.SaveProvenance(dir, pr); err != nil {
		return err
	}

	if c.Target != "" {
		if err := linkIntoProject(dir, c.Target, c.Paper, c.Note, pr); err != nil {
			return err
		}
	}

	ix, err := index.Load()
	if err == nil {
		if _, err := ix.Rebuild(); err == nil {
			_ = ix.Save()
		}
	}
	return nil
}

// linkIntoProject hardlinks the document into a project directory. One copy on
// disk, but a real directory entry — so git, cp and backups all carry the
// content. See docs/STORAGE.md.
func linkIntoProject(src, project string, p *paper.Paper, note string, inboxProv *paper.Provenance) error {
	dst := filepath.Join(project, p.DirName())
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}

	for _, name := range []string{paper.PDFFile, paper.FulltextFile} {
		from := filepath.Join(src, name)
		if _, err := os.Stat(from); err != nil {
			continue
		}
		if err := hardlink(from, filepath.Join(dst, name)); err != nil {
			return err
		}
	}

	if err := paper.SaveInfo(dst, p); err != nil {
		return err
	}
	_ = paper.SaveProvenance(dst, &paper.Provenance{
		SchemaVersion: inboxProv.SchemaVersion,
		MetadataFrom:  inboxProv.MetadataFrom,
		Confidence:    inboxProv.Confidence,
		FulltextFrom:  inboxProv.FulltextFrom,
		SourceURL:     inboxProv.SourceURL,
		AddedAt:       time.Now().UTC(),
	})

	// The note typed in the browser is the reason you saved the paper, written
	// at the one moment you still remember it.
	notes := filepath.Join(dst, paper.NotesFile)
	if _, err := os.Stat(notes); err != nil && note != "" {
		_ = os.WriteFile(notes, []byte("# "+p.Title+"\n\n"+note+"\n"), 0o644)
	}

	_, _ = contents.Update(project)
	return nil
}

// hardlink links, falling back to a copy across filesystems.
func hardlink(from, to string) error {
	_ = os.Remove(to)
	if err := os.Link(from, to); err == nil {
		return nil
	}
	return copyFile(from, to)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// movePDF renames where it can and copies across filesystems, because the
// staging directory lives in /tmp and may be a different mount.
func movePDF(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	return copyFile(from, to)
}
