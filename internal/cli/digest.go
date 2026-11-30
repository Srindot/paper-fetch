package cli

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/srindot/paper-fetch/internal/digest"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
	"github.com/srindot/paper-fetch/internal/paper"
)

// The daily digest: today's arXiv in the categories you follow, ranked by how
// much each preprint resembles your library. In the browser it is the fourth
// root, digest (gd); from the terminal, fetchpaper digest.
//
// The categories live in ~/.config/fetchpaper/digest.yaml, set with
//
//	fetchpaper digest -cat cs.RO,eess.SY,cs.LG
//
// A fetch is kept for six hours in <library>/.cache/digest, so opening the
// digest again costs nothing; R in the browser fetches afresh.

const digestMaxAge = 6 * time.Hour

type digestConfig struct {
	Categories []string `yaml:"categories"`
	Folded     []string `yaml:"folded,omitempty"`       // tags whose section you closed
	OtherShut  bool     `yaml:"other_folded,omitempty"` // "other close matches" is folded
	Show       int      `yaml:"show,omitempty"`         // how many papers above the line
}

// digestShow is how many papers a day's digest puts above the line: what can
// be read over a coffee. The rest wait below it.
const digestShow = 40

// digestFloor is the weakest match worth putting above the line at all, as a
// fraction of the day's best; on a thin day the list is simply shorter.
const digestFloor = 0.15

func (c digestConfig) show() int {
	if c.Show > 0 {
		return c.Show
	}
	return digestShow
}

func digestConfigPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".config")
	}
	return filepath.Join(base, "fetchpaper", "digest.yaml")
}

func loadDigestConfig() digestConfig {
	var cfg digestConfig
	if raw, err := os.ReadFile(digestConfigPath()); err == nil {
		_ = yaml.Unmarshal(raw, &cfg)
	}
	if len(cfg.Categories) == 0 {
		cfg.Categories = digest.DefaultCategories
	}
	return cfg
}

func saveDigestConfig(cfg digestConfig) error {
	f := digestConfigPath()
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	head := "# arXiv categories the fetchpaper digest follows: https://arxiv.org/category_taxonomy\n"
	return os.WriteFile(f, append([]byte(head), raw...), 0o644)
}

func digestCacheDir() string { return filepath.Join(library.Root(), ".cache", "digest") }

// libraryProfile turns every saved paper into the digest's vocabulary.
func libraryProfile(entries []index.Entry) *digest.Profile {
	docs := make([]digest.Doc, 0, len(entries))
	for _, e := range entries {
		d := digest.Doc{Title: e.Title, Tags: e.Tags, Keywords: e.Keywords}
		if p, err := paper.LoadInfo(e.LibraryPath); err == nil {
			d.Abstract = p.Abstract
			for _, a := range p.Authors {
				d.Authors = append(d.Authors, strings.TrimSpace(a.Given+" "+a.Family))
			}
		}
		docs = append(docs, d)
	}
	return digest.NewProfile(docs)
}

// rankedDigest fetches (or reuses) today's preprints and ranks them.
func rankedDigest(entries []index.Entry, refresh bool) ([]digest.Ranked, []string, time.Time, error) {
	cfg := loadDigestConfig()
	es, at, err := digest.Cached(digestCacheDir(), cfg.Categories, digestMaxAge, refresh)
	if err != nil {
		return nil, cfg.Categories, at, err
	}
	return libraryProfile(entries).Rank(es), cfg.Categories, at, nil
}

func cmdDigest(args []string) error {
	fs := flag.NewFlagSet("digest", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cats := fs.String("cat", "", "follow these arXiv categories from now on, comma separated (e.g. cs.RO,eess.SY)")
	n := fs.Int("n", 0, "how many to put above the line (default 40, or show: in digest.yaml)")
	all := fs.Bool("a", false, "include papers shown on earlier days")
	refresh := fs.Bool("r", false, "fetch afresh instead of using today's copy")
	if err := fs.Parse(args); err != nil {
		return errSilent
	}
	if *cats != "" {
		var list []string
		for _, c := range strings.Split(*cats, ",") {
			if c = strings.TrimSpace(c); c != "" {
				list = append(list, c)
			}
		}
		cfg := loadDigestConfig()
		cfg.Categories = list
		if err := saveDigestConfig(cfg); err != nil {
			return err
		}
		fmt.Printf("%s following %s\n\n", ok(gCheck()), strings.Join(list, ", "))
		*refresh = true
	}

	ix, err := index.Load()
	if err != nil {
		return err
	}
	var entries []index.Entry
	for _, e := range ix.Entries {
		entries = append(entries, e)
	}
	ranked, categories, _, err := rankedDigest(entries, *refresh)
	if err != nil {
		return err
	}
	cfg := loadDigestConfig()
	show := cfg.show()
	if *n > 0 {
		show = *n
	}
	now := time.Now()
	seen := digest.LoadSeen(digestCacheDir())
	plan := planDigest(ranked, seen, now.Format("2006-01-02"), *all, show)

	summary := fmt.Sprintf(" · %d read · %d for you", len(ranked), plan.shown())
	if plan.SeenBefore > 0 {
		summary += fmt.Sprintf(" · %d seen before (-a shows them)", plan.SeenBefore)
	}
	fmt.Printf("%s %s\n", accent("today on arXiv"), dim(strings.Join(categories, " · ")+summary))
	if len(entries) == 0 {
		fmt.Println(secondary("  your library is empty, so nothing is ranked yet; newest first"))
	}
	owned := ownedArxiv(entries)
	for _, sec := range plan.Sections {
		fmt.Printf("\n%s %s\n\n", bold(sectionLabel(sec.Topic)), dim(fmt.Sprint(len(sec.Items))))
		for _, r := range sec.Items {
			printPreprint(r, owned[r.ID])
		}
	}
	if len(plan.Below) > 0 {
		fmt.Printf("%s\n", dim(fmt.Sprintf("%d more below the line: fetchpaper digest -n %d", len(plan.Below), show+len(plan.Below))))
	}
	var ids []string
	for _, sec := range plan.Sections {
		for _, r := range sec.Items {
			ids = append(ids, r.ID)
		}
	}
	_ = seen.Mark(digestCacheDir(), ids, now)
	return nil
}

func printPreprint(r digest.Ranked, owned bool) {
	mark := "  "
	if owned {
		mark = ok(gCheck()) + " "
	}
	fmt.Printf("%s%s %s\n", mark, warn(scoreBar(r.Score, 5)), bold(truncate(r.Title, 72)))
	who := ""
	if len(r.Authors) > 0 {
		who = r.Authors[0]
		if len(r.Authors) > 1 {
			who += " et al."
		}
	}
	fmt.Printf("        %s  %s\n", secondary(truncate(who, 40)), dim(r.Primary))
	if len(r.Why) > 0 {
		fmt.Printf("        %s %s\n", dim("matches"), tagged(strings.Join(r.Why, " · ")))
	}
	if r.Author != "" {
		fmt.Printf("        %s %s\n", dim("author you have saved:"), secondary(r.Author))
	}
	fmt.Printf("        %s\n\n", path(r.Link()))
}

// sectionLabel names a digest section.
func sectionLabel(topic string) string {
	switch {
	case topic == "":
		return "other close matches"
	case strings.HasPrefix(topic, digest.LikePrefix):
		return "like " + shortTitle(strings.TrimPrefix(topic, digest.LikePrefix), 44)
	}
	return topic
}

// shortTitle keeps a title to its name ("DiSCo-SLAM: …" to "DiSCo-SLAM") or
// its first words, for a heading.
func shortTitle(t string, n int) string {
	if i := strings.Index(t, ": "); i >= 8 && i <= n {
		return t[:i]
	}
	if len([]rune(t)) <= n {
		return t
	}
	cut := string([]rune(t)[:n])
	if i := strings.LastIndex(cut, " "); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:-") + "…"
}

// digestPlan is a day's digest laid out: what is above the line, grouped by
// topic, and what waits below it.
type digestPlan struct {
	Sections   []digest.Section
	Below      []digest.Ranked // best first
	SeenBefore int             // left out: shown on an earlier day
}

func (p digestPlan) shown() int {
	n := 0
	for _, s := range p.Sections {
		n += len(s.Items)
	}
	return n
}

// planDigest leaves out what you saw on earlier days (unless all), puts the
// best show papers above the line, at most down to digestFloor, and groups
// them by topic.
func planDigest(ranked []digest.Ranked, seen digest.Seen, today string, all bool, show int) digestPlan {
	var plan digestPlan
	floor := digestFloor
	if len(ranked) > 0 && ranked[0].Score == 0 {
		floor = 0 // nothing to rank by: newest first, all of it
	}
	var above []digest.Ranked
	for _, r := range ranked {
		if !all && seen.Before(r.ID, today) {
			plan.SeenBefore++
			continue
		}
		if len(above) < show && r.Score >= floor {
			above = append(above, r)
		} else {
			plan.Below = append(plan.Below, r)
		}
	}
	plan.Sections = digest.Sections(above)
	return plan
}

func ownedArxiv(entries []index.Entry) map[string]bool {
	out := map[string]bool{}
	for _, e := range entries {
		if e.ArxivID != "" {
			out[e.ArxivID] = true
		}
	}
	return out
}

// scoreBar shows a relative score as a short bar.
func scoreBar(score float64, w int) string {
	full, empty := "━", "─"
	if !unicodeOK {
		full, empty = "=", "-"
	}
	n := int(score*float64(w) + 0.5)
	n = max(0, min(w, n))
	return strings.Repeat(full, n) + strings.Repeat(empty, w-n)
}
