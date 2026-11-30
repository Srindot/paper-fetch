package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/paper"
	"golang.org/x/term"
)

// The browser: everything you own, laid out the way a file manager does it.
//
//	root ─┬─ library ───── papers
//	      └─ projects ── a project ── papers
//
// Three panes show what contains you, what you are in, and what is under the
// cursor. The only backgrounds ever painted are the cursor bars and the status
// bar; everything else lets the terminal show through.

const (
	altScreenOn  = "\x1b[?1049h"
	altScreenOff = "\x1b[?1049l"
	cursorHide   = "\x1b[?25l"
	cursorShow   = "\x1b[?25h"
	syncBegin    = "\x1b[?2026h" // the terminal holds the frame until syncEnd,
	syncEnd      = "\x1b[?2026l" // so a redraw never shows half-painted
	clearScreen  = "\x1b[2J"
)

type item struct {
	e index.Entry
	p *paper.Paper

	meta string // title, authors, journal, tags: always searchable
	body string // abstract and full text, filled in the background
}

type pane int

const (
	paneRoot pane = iota
	paneLibrary
	paneProjects
	paneProject
	paneTags
	paneTag
	paneDigest
	paneFind
)

// The roots, always in the left column.
var rootNames = []string{"library", "projects", "tags", "digest", "search"}

// rootSearch is the search tab's place among the roots.
const rootSearch = 4

// rootPanes is the pane each root opens.
var rootPanes = []pane{paneLibrary, paneProjects, paneTags, paneDigest, paneFind}

type tagCount struct {
	name  string
	count int
}

// hit is a clickable region recorded while drawing, so a mouse click can be
// turned back into the thing that was drawn there.
type hit struct {
	x0, x1, y int
	kind      string // root, row, project, tag, field
	idx       int
}

type project struct {
	dir   string
	count int
}

type sortMode int

const (
	sortNewest sortMode = iota
	sortTitle
	sortYear
)

var sortNames = []string{"newest", "title", "year"}

type browser struct {
	mu sync.RWMutex

	all   []*item
	shown []int

	loc      pane
	rootCur  int
	cwd      string
	projects []project
	tags     []tagCount
	scope    string // the project or tag we are inside

	focus     bool // the cursor is in the preview, moving between fields
	fieldCur  int
	detailOff int    // first line of the detail view shown
	menu      string // "", "yank" or "open": a popup waiting for one key
	tagEdit   *tagEditor
	hintKeys  [][]byte   // what each clickable hint in the key bar sends
	cites     *citesView // the citations pane, when open
	digest    *digestView
	pending   byte // the first key of a two-key binding, such as g
	marks     map[string]bool
	hits      []hit
	frame     *canvas             // the last frame drawn, for resolving mouse clicks
	pages     sync.Map            // library path -> page count, from pdfinfo
	spots     sync.Map            // library path -> spotCache: where Okular says you stopped
	gits      map[string]*gitInfo // project dir -> its repository, nil when none; guarded by mu

	find          *finder    // the search tab
	pin           *pinned    // the library narrowed to an author's or keyword's papers
	shownProjects []project  // the projects list after the / filter
	shownTags     []tagCount // the tags list after the / filter

	query  string
	typing bool
	sort   sortMode

	cursor, offset int
	w, h           int

	status    string
	statusBad bool
	confirm   string
	onConfirm func()
	help      bool
	quit      bool

	loaded  int
	gen     int // bumped on reload, so a stale indexer stops
	dirty   atomic.Bool
	changed atomic.Bool // the index changed on disk: reload on the next tick

	incoming atomic.Pointer[[]pendingCapture] // papers whose PDF is still downloading

	graphics  bool
	hidePage  bool // p: give the preview's height to text instead
	thumbs    *thumbs
	lastImage string
	forceFull bool
	raw       *term.State
}

// cmdBrowse opens the browser. With no arguments at all this is what
// `fetchpaper` does, because looking at what you have is the commonest reason
// to run it.
func cmdBrowse(args []string) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}

	b := &browser{}
	cwd, _ := os.Getwd()
	b.cwd = projectRoot(cwd)
	for _, e := range ix.Entries {
		it := &item{e: e, meta: lowerMeta(e)}
		b.all = append(b.all, it)
	}
	b.buildProjects()
	b.buildTags()
	b.marks = map[string]bool{}
	// Open in the library: it is what you came to look at. The two roots stay in
	// the left column, so the other one is a keypress away.
	b.loc = paneLibrary
	if q := strings.Join(args, " "); q != "" {
		b.query = q
	}
	b.refilter()
	if startupNote != "" {
		b.say(startupNote)
	}

	if !interactive() {
		return b.printPlain()
	}

	b.graphics = graphicsOK()
	if b.graphics {
		b.thumbs = newThumbs(func() { b.dirty.Store(true) })
	}
	go b.loadBodies()
	go b.watch()
	return b.run()
}

func (b *browser) run() error {
	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	b.raw = old
	defer func() { term.Restore(fd, b.raw) }()

	os.Stdout.WriteString(altScreenOn + cursorHide + mouseOn)
	defer os.Stdout.WriteString(mouseOff + kittyClear() + cursorShow + altScreenOff)

	return b.loop()
}

// render draws one frame. The whole frame is built in memory and written in a
// single synchronized update.
func (b *browser) render(full bool) {
	b.size()
	if b.forceFull {
		full, b.forceFull = true, false
	}

	c := newCanvas(b.w, b.h)
	img := b.draw(c)

	var sb strings.Builder
	sb.WriteString(syncBegin)
	if full {
		sb.WriteString(clearScreen)
		sb.WriteString(kittyClear())
		b.lastImage = ""
	}
	sb.WriteString(c.String())

	key := ""
	if img != nil {
		key = fmt.Sprintf("%s|%d|%d|%d", img.path, img.row, img.col, img.rows)
	}
	if key != b.lastImage {
		if b.lastImage != "" {
			sb.WriteString(kittyClear())
		}
		if img != nil {
			sb.WriteString(kittyPlace(img.path, img.row, img.col, img.rows))
		}
		b.lastImage = key
	}
	sb.WriteString(syncEnd)
	os.Stdout.WriteString(sb.String())
}

func (b *browser) takeDirty() bool { return b.dirty.Swap(false) }

// suspend hands the terminal to another program — an editor — and takes it
// back afterwards.
func (b *browser) suspend(fn func() error) error {
	fd := int(os.Stdin.Fd())
	os.Stdout.WriteString(mouseOff + kittyClear() + cursorShow + altScreenOff)
	term.Restore(fd, b.raw)

	err := fn()

	if st, rerr := term.MakeRaw(fd); rerr == nil {
		b.raw = st
	}
	os.Stdout.WriteString(altScreenOn + cursorHide + mouseOn)
	b.forceFull = true
	return err
}

// editFile opens a file in $VISUAL or $EDITOR, which may carry arguments.
func (b *browser) editFile(path string) error {
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
	}
	argv := strings.Fields(ed)
	return b.suspend(func() error {
		cmd := exec.Command(argv[0], append(argv[1:], path)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	})
}

// loadBodies reads abstracts and full text in the background, so the browser
// is usable immediately and gets deeper as it goes.
func (b *browser) loadBodies() {
	const cap = 96 << 10
	b.mu.RLock()
	items := append([]*item{}, b.all...)
	gen := b.gen
	b.mu.RUnlock()
	for _, it := range items {
		var sb strings.Builder
		p, _ := paper.LoadInfo(it.e.LibraryPath)
		if p != nil {
			sb.WriteString(strings.ToLower(p.Abstract))
			sb.WriteString(" ")
		}
		if f, err := os.ReadFile(filepath.Join(it.e.LibraryPath, paper.FulltextFile)); err == nil {
			if len(f) > cap {
				f = f[:cap]
			}
			sb.WriteString(strings.ToLower(string(f)))
		}
		b.mu.Lock()
		if b.gen != gen {
			b.mu.Unlock()
			return // a reload replaced these items; its own indexer takes over
		}
		if p != nil && it.p == nil {
			it.p = p
		}
		it.body = sb.String()
		b.loaded++
		b.mu.Unlock()
		b.dirty.Store(true)
	}
}

// ── querying ────────────────────────────────────────────────────────────────

// Query terms are fuzzy; prefixed terms are exact filters:
//
//	tag:vision   author:ho   j:aerospace   type:report
//	year:2020    year:>2015  year:2015-2023
//	rt:4         rt:>=3      is:read  is:unread  is:reading  is:to-read
//	has:notes    has:abstract  has:doi
type filters struct {
	free    []string
	tag     []string
	kw      []string
	author  []string
	journal []string
	typ     []string
	is      []string
	has     []string
	yearLo  int
	yearHi  int
	rateOp  string
	rate    int
}

func parseQuery(q string) filters {
	f := filters{yearHi: 1 << 30}
	for _, tok := range strings.Fields(q) {
		k, v, ok := strings.Cut(tok, ":")
		if !ok || v == "" {
			f.free = append(f.free, tok)
			continue
		}
		v = strings.ToLower(v)
		switch strings.ToLower(k) {
		case "tag", "t", "#":
			f.tag = append(f.tag, v)
		case "kw", "keyword", "k":
			f.kw = append(f.kw, v)
		case "author", "by", "a":
			f.author = append(f.author, v)
		case "j", "journal", "venue":
			f.journal = append(f.journal, v)
		case "type":
			f.typ = append(f.typ, v)
		case "is":
			f.is = append(f.is, v)
		case "has":
			f.has = append(f.has, v)
		case "year", "y":
			switch {
			case strings.Contains(v, "-"):
				lo, hi, _ := strings.Cut(v, "-")
				f.yearLo, _ = strconv.Atoi(lo)
				if n, err := strconv.Atoi(hi); err == nil {
					f.yearHi = n
				}
			case strings.HasPrefix(v, ">"):
				n, _ := strconv.Atoi(strings.TrimPrefix(v, ">"))
				f.yearLo = n + 1
			case strings.HasPrefix(v, "<"):
				n, _ := strconv.Atoi(strings.TrimPrefix(v, "<"))
				f.yearHi = n - 1
			default:
				if n, err := strconv.Atoi(v); err == nil {
					f.yearLo, f.yearHi = n, n
				}
			}
		case "rt", "rating", "stars":
			op := "="
			for _, o := range []string{">=", "<=", ">", "<", "="} {
				if strings.HasPrefix(v, o) {
					op, v = o, strings.TrimPrefix(v, o)
					break
				}
			}
			if n, err := strconv.Atoi(v); err == nil {
				f.rateOp, f.rate = op, n
			}
		default:
			f.free = append(f.free, tok)
		}
	}
	return f
}

func (f filters) match(it *item) (int, bool) {
	e := it.e
	contains := func(hay string, wants []string) bool {
		hay = strings.ToLower(hay)
		for _, w := range wants {
			if !strings.Contains(hay, w) {
				return false
			}
		}
		return true
	}
	for _, want := range f.tag {
		if !anyContains(e.Tags, want) {
			return 0, false
		}
	}
	for _, want := range f.kw {
		if !anyContains(e.Keywords, want) {
			return 0, false
		}
	}
	if !contains(e.Authors, f.author) || !contains(e.Journal, f.journal) {
		return 0, false
	}
	if len(f.typ) > 0 {
		t := ""
		if it.p != nil {
			t = it.p.ItemType
		}
		if !contains(t, f.typ) {
			return 0, false
		}
	}
	if f.yearLo > 0 || f.yearHi < 1<<30 {
		if e.Year == 0 || e.Year < f.yearLo || e.Year > f.yearHi {
			return 0, false
		}
	}
	if f.rateOp != "" {
		r := e.Rating
		ok := map[string]bool{"=": r == f.rate, ">": r > f.rate, "<": r < f.rate,
			">=": r >= f.rate, "<=": r <= f.rate}[f.rateOp]
		if !ok {
			return 0, false
		}
	}
	for _, want := range f.is {
		st := e.Status
		switch want {
		case "unread":
			if st == "read" {
				return 0, false
			}
		case "rated":
			if e.Rating == 0 {
				return 0, false
			}
		default:
			if st != want {
				return 0, false
			}
		}
	}
	for _, want := range f.has {
		switch want {
		case "notes":
			if !hasNotes(it) {
				return 0, false
			}
		case "abstract":
			if it.p == nil || it.p.Abstract == "" {
				return 0, false
			}
		case "doi":
			if e.DOI == "" {
				return 0, false
			}
		case "arxiv":
			if e.ArxivID == "" {
				return 0, false
			}
		}
	}

	total := 1
	for _, term := range f.free {
		// A title hit is what you meant; a word on page nine usually is not.
		if s, ok := fuzzyScore(it.meta, term); ok {
			total += s * 4
			continue
		}
		if it.body != "" && strings.Contains(it.body, strings.ToLower(term)) {
			total += 40
			continue
		}
		return 0, false
	}
	return total, true
}

// hasNotes reports whether any project copy holds notes you wrote.
func hasNotes(it *item) bool {
	for _, u := range it.e.UsedIn {
		if notesWritten(u) > 0 {
			return true
		}
	}
	return false
}

// buildProjects collects every directory holding a paper. The one you
// launched from comes first, because it is the one you most likely want.
func (b *browser) buildProjects() {
	counts := map[string]int{}
	for _, it := range b.all {
		for _, u := range it.e.UsedIn {
			counts[projectOf(u)]++
		}
	}
	b.projects = b.projects[:0]
	for dir, n := range counts {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		b.projects = append(b.projects, project{dir, n})
	}
	dirs := make([]string, 0, len(b.projects))
	for _, p := range b.projects {
		dirs = append(dirs, p.dir)
	}
	go b.lookupGits(dirs)
	b.filterLists()
	sort.Slice(b.projects, func(i, j int) bool {
		ci, cj := b.projects[i].dir == b.cwd, b.projects[j].dir == b.cwd
		if ci != cj {
			return ci
		}
		if b.projects[i].count != b.projects[j].count {
			return b.projects[i].count > b.projects[j].count
		}
		return b.projects[i].dir < b.projects[j].dir
	})
}

// buildTags counts every tag in the library, most used first.
func (b *browser) buildTags() {
	counts := map[string]int{}
	for _, it := range b.all {
		for _, t := range it.e.Tags {
			counts[t]++
		}
	}
	b.tags = b.tags[:0]
	for t, n := range counts {
		b.tags = append(b.tags, tagCount{t, n})
	}
	sort.Slice(b.tags, func(i, j int) bool {
		if b.tags[i].count != b.tags[j].count {
			return b.tags[i].count > b.tags[j].count
		}
		return strings.ToLower(b.tags[i].name) < strings.ToLower(b.tags[j].name)
	})
	names := make([]string, len(b.tags))
	for i, t := range b.tags {
		names[i] = t.name
	}
	assignTagHues(names)
	b.filterLists()
}

func hasTag(it *item, tag string) bool {
	for _, t := range it.e.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

func inScope(it *item, dir string) bool {
	for _, u := range it.e.UsedIn {
		if projectOf(u) == dir {
			return true
		}
	}
	return false
}

func (b *browser) rowCount() int {
	switch b.loc {
	case paneRoot:
		return len(rootNames)
	case paneProjects:
		return len(b.shownProjects)
	case paneTags:
		return len(b.shownTags)
	case paneDigest:
		return len(b.digestRows())
	case paneFind:
		if b.find == nil {
			return 0
		}
		return len(b.find.rows)
	}
	return len(b.shown)
}

func (b *browser) refilter() {
	b.filterLists()
	if b.loc == paneDigest && b.digest != nil {
		q := b.query
		b.relayout(func(dv *digestView) { dv.match = q })
	}
	f := parseQuery(b.query)
	type scored struct{ idx, score int }
	var hits []scored

	b.mu.RLock()
	for i, it := range b.all {
		if b.loc == paneProject && !inScope(it, b.scope) {
			continue
		}
		if b.loc == paneTag && !hasTag(it, b.scope) {
			continue
		}
		if b.pin != nil && b.loc == paneLibrary && !b.pin.items[it] {
			continue
		}
		if s, ok := f.match(it); ok {
			hits = append(hits, scored{i, s})
		}
	}
	b.mu.RUnlock()

	ranked := len(f.free) > 0
	sort.SliceStable(hits, func(i, j int) bool {
		a, c := b.all[hits[i].idx].e, b.all[hits[j].idx].e
		if ranked && hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		switch b.sort {
		case sortTitle:
			return strings.ToLower(a.Title) < strings.ToLower(c.Title)
		case sortYear:
			if a.Year != c.Year {
				return a.Year > c.Year
			}
			return strings.ToLower(a.Title) < strings.ToLower(c.Title)
		}
		if !a.AddedAt.Equal(c.AddedAt) {
			return a.AddedAt.After(c.AddedAt)
		}
		return strings.ToLower(a.Title) < strings.ToLower(c.Title)
	})

	b.shown = b.shown[:0]
	for _, h := range hits {
		b.shown = append(b.shown, h.idx)
	}
	b.clampCursor()
}

func (b *browser) clampCursor() {
	if n := b.rowCount(); b.cursor >= n {
		b.cursor = n - 1
	}
	if b.cursor < 0 {
		b.cursor = 0
	}
}

func (b *browser) current() *item {
	if b.loc == paneFind && b.find != nil {
		if b.cursor >= 0 && b.cursor < len(b.find.rows) {
			return b.find.rows[b.cursor].it // nil unless a paper
		}
		return nil
	}
	if !b.listingPapers() {
		return nil
	}
	if b.cursor < 0 || b.cursor >= len(b.shown) {
		return nil
	}
	return b.all[b.shown[b.cursor]]
}

// listingPapers is true when the middle column holds papers.
func (b *browser) listingPapers() bool {
	return b.loc == paneLibrary || b.loc == paneProject || b.loc == paneTag
}

func (b *browser) papersTagged(tag string) []*item {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var out []*item
	for _, it := range b.all {
		if hasTag(it, tag) {
			out = append(out, it)
		}
	}
	return out
}

func (b *browser) papersIn(dir string) []*item {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var out []*item
	for _, it := range b.all {
		if inScope(it, dir) {
			out = append(out, it)
		}
	}
	return out
}

func (b *browser) allItems() []*item {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]*item{}, b.all...)
}

// projectsOf names the projects a paper is filed in.
func projectsOf(it *item) []string {
	var out []string
	seen := map[string]bool{}
	for _, u := range it.e.UsedIn {
		d := filepath.Base(projectOf(u))
		if d != "" && d != "." && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func (b *browser) paperFor(it *item) (*paper.Paper, error) {
	b.mu.RLock()
	p := it.p
	b.mu.RUnlock()
	if p != nil {
		return p, nil
	}
	p, err := paper.LoadInfo(it.e.LibraryPath)
	if err == nil {
		b.mu.Lock()
		it.p = p
		b.mu.Unlock()
	}
	return p, err
}

func (b *browser) size() {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 40 {
		w = 80
	}
	if err != nil || h < 10 {
		h = 24
	}
	b.w, b.h = w, h
}

// listRows is the pane height: the terminal less the header and status bars.
func (b *browser) listRows() int {
	// The header, then the panes, then the key bar and the status bar.
	reserved := 2
	if b.hintsShown() {
		reserved = 3
	}
	if n := b.h - reserved; n > 3 {
		return n
	}
	return 3
}

func (b *browser) scroll(rows int) {
	// Keep a little context above and below the cursor, as yazi does.
	margin := 2
	if rows < 8 {
		margin = 0
	}
	if b.cursor < b.offset+margin {
		b.offset = b.cursor - margin
	}
	if b.cursor >= b.offset+rows-margin {
		b.offset = b.cursor - rows + margin + 1
	}
	if max := b.rowCount() - rows; b.offset > max {
		b.offset = max
	}
	if b.offset < 0 {
		b.offset = 0
	}
}

// printPlain is the fallback when either end is redirected.
func (b *browser) printPlain() error {
	for _, i := range b.shown {
		e := b.all[i].e
		fmt.Println(e.Title)
		if e.Authors != "" {
			fmt.Println("  " + e.Authors)
		}
	}
	return nil
}

func anyContains(list []string, want string) bool {
	for _, t := range list {
		if strings.Contains(strings.ToLower(t), want) {
			return true
		}
	}
	return false
}

// lookupGits finds out, in the background, which projects are git
// repositories and whose they are. Each is asked once per session.
func (b *browser) lookupGits(dirs []string) {
	b.mu.Lock()
	if b.gits == nil {
		b.gits = map[string]*gitInfo{}
	}
	var todo []string
	for _, d := range dirs {
		if _, asked := b.gits[d]; !asked {
			b.gits[d] = nil
			todo = append(todo, d)
		}
	}
	b.mu.Unlock()
	if len(todo) == 0 {
		return
	}
	me := gitUser()
	for _, d := range todo {
		gi := lookupGit(d, me)
		if gi == nil {
			continue
		}
		b.mu.Lock()
		b.gits[d] = gi
		b.mu.Unlock()
		b.dirty.Store(true)
	}
}

func (b *browser) gitOf(dir string) *gitInfo {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.gits[dir]
}

// owner is how a repository's author is named in a list.
func (gi *gitInfo) owner() string {
	switch {
	case gi.Mine:
		return "you"
	case gi.Author != "":
		return gi.Author
	case gi.Remote != "":
		return strings.SplitN(gi.Remote, "/", 2)[0]
	}
	return "git"
}

// filterLists applies the / filter to the projects and tags lists: every
// word must appear in a project's path (or its repository's owner) or in a
// tag's name.
func (b *browser) filterLists() {
	words := findWords(b.query)
	b.shownProjects = b.shownProjects[:0]
	for _, pr := range b.projects {
		hay := pr.dir
		if b.loc == paneProjects && len(words) > 0 {
			if gi := b.gitOf(pr.dir); gi != nil {
				hay += " " + gi.Author + " " + gi.Remote
			}
		}
		if b.loc != paneProjects || len(words) == 0 || hasAll(hay, words) {
			b.shownProjects = append(b.shownProjects, pr)
		}
	}
	b.shownTags = b.shownTags[:0]
	for _, t := range b.tags {
		if b.loc != paneTags || len(words) == 0 || hasAll(t.name, words) {
			b.shownTags = append(b.shownTags, t)
		}
	}
}
