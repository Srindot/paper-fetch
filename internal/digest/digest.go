// Package digest is a daily reading list: the newest arXiv preprints in the
// categories you follow, ranked by how much they resemble the papers you
// have already saved.
//
// Your library is the filter. Its tags, publisher keywords, titles and
// abstracts become a profile of weighted words and two-word phrases; each new
// preprint is scored by the profile words in its title and abstract, rare
// words counting for more, and a preprint by an author you have saved gets a
// boost. No model, no account, nothing sent anywhere but a category query to
// arXiv. Every score comes with the words that earned it, so you can see why
// a paper is near the top.
package digest

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Entry is one preprint.
type Entry struct {
	ID         string    `json:"id"` // 2611.34936, without the version
	Title      string    `json:"title"`
	Abstract   string    `json:"abstract"`
	Authors    []string  `json:"authors"`
	Categories []string  `json:"categories"`
	Primary    string    `json:"primary"`
	Published  time.Time `json:"published"`
}

// Link is the preprint's arXiv page, where the browser extension can save it.
func (e Entry) Link() string { return "https://arxiv.org/abs/" + e.ID }

// PDFLink is the PDF itself.
func (e Entry) PDFLink() string { return "https://arxiv.org/pdf/" + e.ID }

// Ranked is an entry with its score and the reasons for it.
type Ranked struct {
	Entry
	Score  float64  // relative: 1 is the best of the day
	Why    []string // the profile words and phrases it matched, strongest first
	Author string   // an author you have saved, if any
	Topic  string   // "#tag" (or "#a · #b"), or "like: <title>" of yours; "" for none
}

// Doc is one paper of yours, as the profile sees it.
type Doc struct {
	Title    string
	Abstract string
	Tags     []string
	Keywords []string
	Authors  []string
}

// DefaultCategories suit a robotics and control library.
var DefaultCategories = []string{"cs.RO", "eess.SY", "cs.LG", "cs.CV"}

// Days of announcements to keep: arXiv announces in batches, so the newest
// two days of submissions cover one full mailing.
const Days = 2

// arXiv's API is paged. Four busy categories announce well over a thousand
// papers in two days, so the newest Days are fetched a page at a time until
// the window is covered. arXiv asks clients to pause between requests.
var (
	pageSize = 500
	maxPages = 8
	pause    = 3 * time.Second
)

var client = &http.Client{Timeout: 60 * time.Second}

var apiBase = "https://export.arxiv.org/api/query" // a variable for tests

// Fetch asks arXiv for the newest Days of submissions in the categories.
func Fetch(categories []string) ([]Entry, error) {
	if len(categories) == 0 {
		return nil, errors.New("no categories to follow")
	}
	var q []string
	for _, c := range categories {
		q = append(q, "cat:"+c)
	}
	query := strings.Join(q, " OR ")

	var all []Entry
	var newest time.Time
	for page := 0; page < maxPages; page++ {
		if page > 0 {
			time.Sleep(pause)
		}
		es, err := fetchPage(query, page*pageSize)
		if err != nil {
			if page > 0 {
				break // keep what arrived; the window is merely shorter
			}
			return nil, err
		}
		all = append(all, es...)
		if len(es) < pageSize {
			break // the end of the listing
		}
		oldest := es[0].Published
		for _, e := range es {
			if e.Published.After(newest) {
				newest = e.Published
			}
			if e.Published.Before(oldest) {
				oldest = e.Published
			}
		}
		if oldest.Before(newest.Add(-Days * 24 * time.Hour)) {
			break // the window is covered
		}
	}
	return recent(dedupeEntries(all)), nil
}

// dedupeEntries drops repeats, which paging over a listing that grows while
// it is read can produce.
func dedupeEntries(es []Entry) []Entry {
	seen := map[string]bool{}
	out := es[:0]
	for _, e := range es {
		if !seen[e.ID] {
			seen[e.ID] = true
			out = append(out, e)
		}
	}
	return out
}

func fetchPage(query string, start int) ([]Entry, error) {
	u := apiBase + "?" + url.Values{
		"search_query": {query},
		"sortBy":       {"submittedDate"},
		"sortOrder":    {"descending"},
		"start":        {fmt.Sprint(start)},
		"max_results":  {fmt.Sprint(pageSize)},
	}.Encode()
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "fetchpaper")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach arXiv: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("arXiv answered %s", resp.Status)
	}
	var feed struct {
		Entries []struct {
			ID        string `xml:"id"`
			Title     string `xml:"title"`
			Summary   string `xml:"summary"`
			Published string `xml:"published"`
			Authors   []struct {
				Name string `xml:"name"`
			} `xml:"author"`
			Categories []struct {
				Term string `xml:"term,attr"`
			} `xml:"category"`
			Primary struct {
				Term string `xml:"term,attr"`
			} `xml:"primary_category"`
		} `xml:"entry"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
		return nil, fmt.Errorf("arXiv sent something unreadable: %w", err)
	}

	var out []Entry
	for _, f := range feed.Entries {
		e := Entry{
			ID:       arxivID(f.ID),
			Title:    squash(f.Title),
			Abstract: squash(f.Summary),
			Primary:  f.Primary.Term,
		}
		e.Published, _ = time.Parse(time.RFC3339, f.Published)
		for _, a := range f.Authors {
			e.Authors = append(e.Authors, squash(a.Name))
		}
		for _, c := range f.Categories {
			e.Categories = append(e.Categories, c.Term)
		}
		if e.ID != "" && e.Title != "" {
			out = append(out, e)
		}
	}
	return out, nil
}

// recent keeps the newest Days of submissions, measured from the newest one,
// so a quiet weekend does not empty the list.
func recent(es []Entry) []Entry {
	var newest time.Time
	for _, e := range es {
		if e.Published.After(newest) {
			newest = e.Published
		}
	}
	cut := newest.Add(-Days * 24 * time.Hour)
	var out []Entry
	for _, e := range es {
		if !e.Published.Before(cut) {
			out = append(out, e)
		}
	}
	return out
}

var versionRe = regexp.MustCompile(`v\d+$`)

func arxivID(u string) string {
	i := strings.Index(u, "/abs/")
	if i < 0 {
		return ""
	}
	return versionRe.ReplaceAllString(u[i+5:], "")
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// ── cache ───────────────────────────────────────────────────────────────────

// Cached returns today's entries for the categories from dir, fetching them
// when there are none or they are older than maxAge. refresh forces a fetch.
func Cached(dir string, categories []string, maxAge time.Duration, refresh bool) ([]Entry, time.Time, error) {
	file := filepath.Join(dir, cacheName(categories))
	if !refresh {
		if fi, err := os.Stat(file); err == nil && time.Since(fi.ModTime()) < maxAge {
			if raw, err := os.ReadFile(file); err == nil {
				var es []Entry
				if json.Unmarshal(raw, &es) == nil {
					return es, fi.ModTime(), nil
				}
			}
		}
	}
	es, err := Fetch(categories)
	if err != nil {
		return nil, time.Time{}, err
	}
	// arXiv sometimes answers with an empty feed; keeping that for hours
	// would hide the day's papers until R is pressed.
	if len(es) > 0 {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			if raw, err := json.Marshal(es); err == nil {
				_ = writeAtomic(file, raw)
			}
		}
	}
	return es, time.Now(), nil
}

func cacheName(categories []string) string {
	cs := append([]string{}, categories...)
	sort.Strings(cs)
	sum := sha1.Sum([]byte(strings.Join(cs, ",")))
	return "arxiv-" + hex.EncodeToString(sum[:4]) + ".json"
}

// ── ranking ─────────────────────────────────────────────────────────────────

// Profile is the weighted vocabulary of your library.
type Profile struct {
	terms   map[string]float64
	authors map[string][]person // surname -> the people of that name you have saved
	topics  map[string]*topic   // tag -> the vocabulary of the papers carrying it
	phrases map[string]bool     // your tags as phrases, common words and all
}

// LikePrefix starts the topic of an untagged paper of yours.
const LikePrefix = "like: "

func dedupeTags(ts []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range ts {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// topic is the profile of one tag (or tags that go together, or one untagged
// paper): only the papers it covers.
type topic struct {
	terms map[string]float64
	docs  int
}

// tagWords lets a tag written world-models match the words world models.
var tagWords = strings.NewReplacer("-", " ", "_", " ", "/", " ")

type person struct {
	given string // lowercase first name, or just its initial
	name  string // as written
}

// NewProfile builds the vocabulary: your tags weigh most, then the
// publishers' keywords, then titles, then abstracts.
func NewProfile(docs []Doc) *Profile {
	p := &Profile{terms: map[string]float64{}, authors: map[string][]person{}, topics: map[string]*topic{},
		phrases: map[string]bool{}}
	add := func(into map[string]float64, text string, w float64) {
		for _, t := range terms(text) {
			into[t] += w
		}
	}
	addDoc := func(into map[string]float64, d Doc) {
		for _, t := range d.Tags {
			add(into, tagWords.Replace(t), 4)
			// A tag is yours, so it counts even when it is made of words
			// too common to weigh on their own ("world models").
			if ph := tagPhrase(t); ph != "" {
				into[ph] += 4
				p.phrases[ph] = true
			}
		}
		for _, k := range d.Keywords {
			add(into, k, 2)
		}
		add(into, d.Title, 2)
		add(into, d.Abstract, 0.5)
	}
	// Topics. Tags that always travel together (every paper with one has the
	// others) describe the same papers, so they make one topic rather than
	// several that would tie. A paper with no tags is a topic of its own:
	// "like World Models" organises the day before you have tagged anything.
	tagDocs := map[string][]int{}
	for i, d := range docs {
		for _, t := range dedupeTags(d.Tags) {
			tagDocs[t] = append(tagDocs[t], i)
		}
	}
	bySet := map[string][]string{}
	for t, ids := range tagDocs {
		sig := fmt.Sprint(ids)
		bySet[sig] = append(bySet[sig], t)
	}
	for _, tags := range bySet {
		sort.Slice(tags, func(i, j int) bool { return strings.ToLower(tags[i]) < strings.ToLower(tags[j]) })
		key := "#" + strings.Join(tags, " · #")
		tp := &topic{terms: map[string]float64{}}
		for _, i := range tagDocs[tags[0]] {
			addDoc(tp.terms, docs[i])
			tp.docs++
		}
		p.topics[key] = tp
	}
	for _, d := range docs {
		if len(d.Tags) == 0 && d.Title != "" {
			tp := &topic{terms: map[string]float64{}, docs: 1}
			addDoc(tp.terms, d)
			p.topics[LikePrefix+d.Title] = tp
		}
	}

	for _, d := range docs {
		addDoc(p.terms, d)
		for _, a := range d.Authors {
			if given, surname := splitName(a); surname != "" {
				p.authors[surname] = append(p.authors[surname], person{given, a})
			}
		}
	}
	return p
}

// Empty reports whether there is anything to rank by.
func (p *Profile) Empty() bool { return len(p.terms) == 0 }

// Rank scores the entries against the profile, best first.
func (p *Profile) Rank(es []Entry) []Ranked {
	// Rare words say more: a word in every abstract today ("learning",
	// "model") is weighed down, one in three of them ("glauert") up.
	df := map[string]int{}
	docTerms := make([][]string, len(es))
	for i, e := range es {
		ts := append(terms(e.Title), terms(e.Title)...) // the title counts twice
		ts = append(ts, terms(e.Abstract)...)
		inTitle := p.tagMatches(e.Title, ts)
		ts = append(ts, p.tagMatches(e.Abstract, ts)...)
		ts = append(append(ts, inTitle...), inTitle...)
		docTerms[i] = ts
		seen := map[string]bool{}
		for _, t := range ts {
			if !seen[t] {
				seen[t] = true
				df[t]++
			}
		}
	}
	n := float64(len(es))

	// measure scores one preprint against a vocabulary.
	measure := func(vocab map[string]float64, ts []string) (float64, map[string]float64) {
		contrib := map[string]float64{}
		for _, t := range ts {
			w, ok := vocab[t]
			if !ok {
				continue
			}
			idf := math.Log(1 + n/float64(1+df[t]))
			contrib[t] += math.Log1p(w) * idf
		}
		s := 0.0
		for _, v := range contrib {
			s += v
		}
		return s / math.Sqrt(float64(len(ts)+20)), contrib
	}

	out := make([]Ranked, len(es))
	best := 0.0
	for i, e := range es {
		score, contrib := measure(p.terms, docTerms[i])

		r := Ranked{Entry: e}
		for _, a := range e.Authors {
			if name := p.savedAuthor(a); name != "" {
				r.Author = name
				score *= 1.5
				score += 0.5
				break
			}
		}
		r.Score = score
		r.Why = topTerms(contrib, 4)

		// The topic: the tag whose papers it resembles most. A tag with many
		// papers has a larger vocabulary, so its score is evened out by size.
		bestTopic := 0.0
		for tag, tp := range p.topics {
			s, _ := measure(tp.terms, docTerms[i])
			s /= math.Sqrt(float64(tp.docs))
			if s > bestTopic || (s == bestTopic && s > 0 && tag < r.Topic) {
				bestTopic, r.Topic = s, tag
			}
		}
		out[i] = r
		best = math.Max(best, score)
	}
	if best > 0 {
		for i := range out {
			out[i].Score /= best
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out
}

// topTerms names the strongest contributions, preferring a phrase to the
// words inside it.
func topTerms(contrib map[string]float64, n int) []string {
	type kv struct {
		t string
		v float64
	}
	var all []kv
	for t, v := range contrib {
		all = append(all, kv{t, v})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].v != all[j].v {
			return all[i].v > all[j].v
		}
		return all[i].t < all[j].t
	})
	var out []string
	for _, x := range all {
		covered := false
		for _, o := range out {
			if strings.Contains(o, x.t) || strings.Contains(x.t, o) {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, x.t)
		}
		if len(out) == n {
			break
		}
	}
	return out
}

// terms splits text into lowercase words and adjacent two-word phrases,
// dropping short and common words and folding simple plurals.
func terms(text string) []string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-'
	}) {
		w = strings.Trim(w, "-")
		if len(w) < 3 || stop[w] || isNumber(w) {
			words = append(words, "") // a break between phrases
			continue
		}
		words = append(words, stem(w))
	}
	var out []string
	for i, w := range words {
		if w == "" {
			continue
		}
		out = append(out, w)
		if i+1 < len(words) && words[i+1] != "" {
			out = append(out, w+" "+words[i+1])
		}
	}
	return out
}

func stem(w string) string {
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 5:
		return w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "ss"), strings.HasSuffix(w, "us"), strings.HasSuffix(w, "is"):
		return w
	case strings.HasSuffix(w, "s") && len(w) > 4:
		return w[:len(w)-1]
	}
	return w
}

func isNumber(w string) bool {
	for _, r := range w {
		if !unicode.IsDigit(r) && r != '-' {
			return false
		}
	}
	return true
}

// savedAuthor returns the saved author a preprint author is, or "". The
// surnames must agree, and so must the first names: in full when both are
// written out ("Yewei Huang" is not "Yangyu Huang"), by initial only when
// one side gives just an initial ("Y. Huang").
func (p *Profile) savedAuthor(name string) string {
	given, surname := splitName(name)
	if surname == "" {
		return ""
	}
	for _, q := range p.authors[surname] {
		a, b := given, q.given
		if len([]rune(a)) == 1 || len([]rune(b)) == 1 {
			if []rune(a)[0] == []rune(b)[0] {
				return q.name
			}
			continue
		}
		if a == b {
			return q.name
		}
	}
	return ""
}

// splitName gives a lowercase first name (or initial) and surname, from
// "Marjan Dodic", "M. Dodic" or "Dodic, Marjan".
func splitName(name string) (given, surname string) {
	name = strings.TrimSpace(name)
	if i := strings.Index(name, ","); i > 0 {
		name = strings.TrimSpace(name[i+1:]) + " " + name[:i]
	}
	f := strings.Fields(strings.ToLower(name))
	if len(f) < 2 {
		return "", ""
	}
	given = strings.TrimRight(f[0], ".")
	if given == "" {
		return "", ""
	}
	return given, f[len(f)-1]
}

var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the and for with from that this these those their there which where when what
	into onto over under than then also such can are was were has have had not but its our your they them via
	using use used based approach approaches method methods paper propose proposed present presents show shows
	shown result results new novel work works study studies problem problems task tasks two three one first
	however while both each more most other some well high low large small able between through within without
	across while further first second recent recently existing significant significantly demonstrate
	demonstrates experiments experimental performance state art framework frameworks system systems model
	models data learning network networks analysis different various provide provides real world many
	several only all any how may will would could should achieve achieves allow allows enable enables
	effective efficient improve improved improves introduce introduces etc due key main given level`) {
		stop[w] = true
	}
}

// writeAtomic replaces path with raw through a temporary file of its own, so
// two writers at once cannot interleave in one temporary.
func writeAtomic(path string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, werr := f.Write(raw)
	cerr := f.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(f.Name(), path)
	}
	if werr != nil {
		os.Remove(f.Name())
	}
	return werr
}

// Section is one topic of the digest, best first within it.
type Section struct {
	Topic string // "" for the papers that match none of your tags
	Items []Ranked
}

// Sections groups ranked preprints by topic, ordering the sections by their
// best paper, with the unfiled ones last.
func Sections(rs []Ranked) []Section {
	idx := map[string]int{}
	var out []Section
	for _, r := range rs {
		i, ok := idx[r.Topic]
		if !ok {
			i = len(out)
			idx[r.Topic] = i
			out = append(out, Section{Topic: r.Topic})
		}
		out[i].Items = append(out[i].Items, r)
	}
	// A "like" section of one paper is no organisation: those join the rest.
	merged := out[:0]
	var loose []Ranked
	for _, sec := range out {
		if strings.HasPrefix(sec.Topic, LikePrefix) && len(sec.Items) < 2 {
			loose = append(loose, sec.Items...)
			continue
		}
		merged = append(merged, sec)
	}
	out = merged
	if len(loose) > 0 {
		found := false
		for i := range out {
			if out[i].Topic == "" {
				out[i].Items = append(out[i].Items, loose...)
				found = true
			}
		}
		if !found {
			out = append(out, Section{Items: loose})
		}
	}
	for i := range out {
		sort.SliceStable(out[i].Items, func(a, b int) bool { return out[i].Items[a].Score > out[i].Items[b].Score })
	}
	sort.SliceStable(out, func(a, b int) bool {
		if (out[a].Topic == "") != (out[b].Topic == "") {
			return out[b].Topic == ""
		}
		return out[a].Items[0].Score > out[b].Items[0].Score
	})
	return out
}

// Seen remembers the day each preprint was first shown to you, so tomorrow's
// digest, whose two-day window overlaps today's, can leave them out.
type Seen map[string]string // arXiv id -> 2006-01-02

const seenFile = "seen.json"

// seenKeep is how long a sighting is remembered: well past the window.
const seenKeep = 14 * 24 * time.Hour

// LoadSeen reads what has been shown before.
func LoadSeen(dir string) Seen {
	s := Seen{}
	if raw, err := os.ReadFile(filepath.Join(dir, seenFile)); err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

// Before reports whether a preprint was shown on an earlier day than today.
func (s Seen) Before(id, today string) bool {
	d, ok := s[id]
	return ok && d < today
}

// Mark records the preprints shown today, keeping the day each was first
// shown, and forgets sightings older than two weeks.
func (s Seen) Mark(dir string, ids []string, now time.Time) error {
	today := now.Format("2006-01-02")
	changed := false
	for _, id := range ids {
		if _, ok := s[id]; !ok {
			s[id] = today
			changed = true
		}
	}
	old := now.Add(-seenKeep).Format("2006-01-02")
	for id, d := range s {
		if d < old {
			delete(s, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, seenFile), raw)
}

// words splits text into lowercase stemmed words, keeping the common ones.
func words(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		out = append(out, stem(w))
	}
	return out
}

// tagPhrase is a tag as the words a title would spell it in.
func tagPhrase(tag string) string { return strings.Join(words(tagWords.Replace(tag)), " ") }

// tagMatches finds your tags, as phrases of up to three words, in text,
// leaving out any that ordinary terms already counted.
func (p *Profile) tagMatches(text string, have []string) []string {
	if len(p.phrases) == 0 {
		return nil
	}
	counted := map[string]bool{}
	for _, t := range have {
		counted[t] = true
	}
	ws := words(text)
	var out []string
	for n := 1; n <= 3; n++ {
		for i := 0; i+n <= len(ws); i++ {
			ph := strings.Join(ws[i:i+n], " ")
			if p.phrases[ph] && !counted[ph] {
				out = append(out, ph)
			}
		}
	}
	return out
}
