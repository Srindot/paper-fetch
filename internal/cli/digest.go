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
	n := fs.Int("n", 15, "how many to show")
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
		if err := saveDigestConfig(digestConfig{Categories: list}); err != nil {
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
	fmt.Printf("%s %s\n\n", accent("today on arXiv"), dim(strings.Join(categories, " · ")+fmt.Sprintf(" · %d new", len(ranked))))
	if len(entries) == 0 {
		fmt.Println(secondary("  your library is empty, so nothing is ranked yet; newest first"))
	}
	owned := ownedArxiv(entries)
	for i, r := range ranked {
		if i == *n {
			break
		}
		mark := "  "
		if owned[r.ID] {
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
	return nil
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
