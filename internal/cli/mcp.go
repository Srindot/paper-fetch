package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/srindot/paper-fetch/internal/citations"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/paper"
)

// fetchpaper mcp: your library as a Model Context Protocol server, so an AI
// assistant such as Claude Code can work from the papers you have actually
// saved — search them, read their full text, pull your notes and the exact
// BibTeX with your cite keys — instead of citing from memory.
//
//	claude mcp add fetchpaper -- fetchpaper mcp
//
// It speaks JSON-RPC 2.0 over stdin and stdout, one message per line, as the
// MCP stdio transport specifies. Everything is read-only except add_tags.
// Nothing leaves the machine: the one tool that can reach the network,
// get_citations, asks OpenAlex only when a paper's list is not cached yet.

const mcpProtocol = "2025-06-18"

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func cmdMCP(args []string) error {
	cwd, _ := os.Getwd()
	return serveMCP(os.Stdin, os.Stdout, cwd)
}

// serveMCP runs the protocol until in closes. cwd is the project the
// assistant is working in, the default for list_project.
func serveMCP(in io.Reader, out io.Writer, cwd string) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	enc := json.NewEncoder(out)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"),
				Error: &rpcError{-32700, "parse error"}})
			continue
		}
		res, rerr := handleMCP(req, cwd)
		if len(req.ID) == 0 {
			continue // a notification: no reply
		}
		resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
		if rerr != nil {
			resp.Error = rerr
		} else {
			resp.Result = res
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return sc.Err()
}

func handleMCP(req rpcRequest, cwd string) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := p.ProtocolVersion
		if version == "" {
			version = mcpProtocol
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "fetchpaper", "version": Version},
			"instructions": "The user's own research library. Search it before citing from memory; " +
				"read_fulltext gives the paper's text; get_bibtex gives entries with the user's cite keys. " +
				"Papers are identified by the id that search_papers returns.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": mcpTools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		text, err := callTool(p.Name, p.Arguments, cwd)
		if err != nil {
			// Tool failures are results the model can read, not protocol errors.
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": err.Error()}}, "isError": true}, nil
		}
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}}, nil
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return nil, nil
	}
	return nil, &rpcError{-32601, "method not found: " + req.Method}
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

var idArg = str("The paper's id from search_papers. A cite key, a DOI or an arXiv id also works.")

var mcpTools = []map[string]any{
	{
		"name": "search_papers",
		"description": "Search the user's library: titles, authors, journals, tags, publisher keywords and the full text of every paper. " +
			"Returns ids, cite keys, titles, authors, years and tags, best matches first, with the passage matched when the hit is in the text.",
		"inputSchema": schema(map[string]any{
			"query": str("Words to look for. Empty lists everything, newest first."),
			"limit": map[string]any{"type": "integer", "description": "At most this many results (default 20)."},
		}),
	},
	{
		"name":        "get_paper",
		"description": "Everything known about one paper: full metadata, abstract, tags, keywords, reading status, rating, the user's notes from every project, and its BibTeX.",
		"inputSchema": schema(map[string]any{"id": idArg}, "id"),
	},
	{
		"name": "read_fulltext",
		"description": "The paper's full text, extracted from its PDF, in chunks. Use offset to continue where the last chunk ended. " +
			"Equations and tables may be imperfect, as with any PDF extraction.",
		"inputSchema": schema(map[string]any{
			"id":        idArg,
			"offset":    map[string]any{"type": "integer", "description": "Character offset to start from (default 0)."},
			"max_chars": map[string]any{"type": "integer", "description": "Chunk size (default 20000, at most 60000)."},
		}, "id"),
	},
	{
		"name":        "get_bibtex",
		"description": "BibTeX entries, with the user's cite keys, for one or more papers.",
		"inputSchema": schema(map[string]any{"ids": map[string]any{"type": "array", "items": idArg, "description": "Paper ids."}}, "ids"),
	},
	{
		"name": "list_project",
		"description": "The papers filed in a project — a directory with a literature_survey shelf — with the user's notes for each. " +
			"Defaults to the directory the assistant is working in.",
		"inputSchema": schema(map[string]any{"dir": str("A project directory. Defaults to the current one.")}),
	},
	{
		"name":        "list_tags",
		"description": "Every tag the user has given papers, with how many papers carry it.",
		"inputSchema": schema(map[string]any{}),
	},
	{
		"name": "get_citations",
		"description": "What a paper cites, or what cites it, from OpenAlex, marking the ones already in the library. " +
			"Cached after the first lookup; the first lookup needs the network.",
		"inputSchema": schema(map[string]any{
			"id":        idArg,
			"direction": map[string]any{"type": "string", "enum": []string{"references", "cited_by"}, "description": "Default references."},
		}, "id"),
	},
	{
		"name":        "add_tags",
		"description": "Add tags to a paper in the user's library. The only tool that changes anything; use it when the user asks.",
		"inputSchema": schema(map[string]any{
			"id":   idArg,
			"tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		}, "id", "tags"),
	},
}

func callTool(name string, raw json.RawMessage, cwd string) (string, error) {
	var a struct {
		Query     string   `json:"query"`
		Limit     int      `json:"limit"`
		ID        string   `json:"id"`
		IDs       []string `json:"ids"`
		Offset    int      `json:"offset"`
		MaxChars  int      `json:"max_chars"`
		Dir       string   `json:"dir"`
		Direction string   `json:"direction"`
		Tags      []string `json:"tags"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return "", fmt.Errorf("bad arguments: %v", err)
		}
	}
	ix, err := index.Load()
	if err != nil {
		return "", err
	}
	entries := make([]index.Entry, 0, len(ix.Entries))
	for _, e := range ix.Entries {
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].AddedAt.After(entries[j].AddedAt) })

	switch name {
	case "search_papers":
		return mcpSearch(entries, a.Query, a.Limit), nil
	case "get_paper":
		e, err := resolvePaper(entries, a.ID)
		if err != nil {
			return "", err
		}
		return mcpPaper(e), nil
	case "read_fulltext":
		e, err := resolvePaper(entries, a.ID)
		if err != nil {
			return "", err
		}
		return mcpFulltext(e, a.Offset, a.MaxChars)
	case "get_bibtex":
		var out []string
		for _, id := range a.IDs {
			e, err := resolvePaper(entries, id)
			if err != nil {
				return "", err
			}
			out = append(out, bibOf(e))
		}
		return strings.Join(out, "\n\n"), nil
	case "list_project":
		dir := a.Dir
		if dir == "" {
			dir = cwd
		}
		return mcpProject(entries, dir), nil
	case "list_tags":
		counts := map[string]int{}
		for _, e := range entries {
			for _, t := range e.Tags {
				counts[t]++
			}
		}
		if len(counts) == 0 {
			return "No tags yet.", nil
		}
		var lines []string
		for _, t := range sortedByCount(counts) {
			lines = append(lines, fmt.Sprintf("%s (%d)", t, counts[t]))
		}
		return strings.Join(lines, "\n"), nil
	case "get_citations":
		e, err := resolvePaper(entries, a.ID)
		if err != nil {
			return "", err
		}
		return mcpCitations(entries, e, a.Direction)
	case "add_tags":
		e, err := resolvePaper(entries, a.ID)
		if err != nil {
			return "", err
		}
		current := e.Tags
		if p, err := paper.LoadInfo(e.LibraryPath); err == nil {
			current = p.Tags // the file wins over the index: it may be edited by hand
		}
		tags := applyTagChange(current, a.Tags, nil)
		if err := paper.SetTags(e.LibraryPath, tags); err != nil {
			return "", err
		}
		refreshIndex()
		return "Tags now: " + strings.Join(tags, ", "), nil
	}
	return "", fmt.Errorf("no tool called %q", name)
}

func paperID(e index.Entry) string { return filepath.Base(e.LibraryPath) }

// resolvePaper finds a paper by its id (the library directory name), its
// cite key, its DOI or its arXiv id.
func resolvePaper(entries []index.Entry, id string) (index.Entry, error) {
	id = strings.TrimSpace(id)
	low := strings.ToLower(id)
	for _, prefix := range []string{"doi:", "arxiv:"} {
		low = strings.TrimPrefix(low, prefix)
	}
	low = strings.TrimSpace(low)
	if low == "" {
		// An empty id would otherwise match the first paper without a DOI.
		return index.Entry{}, fmt.Errorf("give a paper id; search_papers lists them")
	}
	for _, e := range entries {
		if paperID(e) == id || (e.DOI != "" && strings.ToLower(e.DOI) == low) ||
			(e.ArxivID != "" && strings.ToLower(e.ArxivID) == low) {
			return e, nil
		}
	}
	for _, e := range entries {
		if p, err := paper.LoadInfo(e.LibraryPath); err == nil && strings.EqualFold(p.CiteKey(), id) {
			return e, nil
		}
	}
	return index.Entry{}, fmt.Errorf("no paper %q in the library; search_papers lists the ids", id)
}

func summaryLine(e index.Entry) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- id: %s\n  title: %s\n", paperID(e), e.Title)
	if p, err := paper.LoadInfo(e.LibraryPath); err == nil {
		fmt.Fprintf(&b, "  cite key: %s\n", p.CiteKey())
	}
	if e.Authors != "" {
		fmt.Fprintf(&b, "  authors: %s\n", e.Authors)
	}
	if e.Year > 0 {
		fmt.Fprintf(&b, "  year: %d\n", e.Year)
	}
	if e.Journal != "" {
		fmt.Fprintf(&b, "  venue: %s\n", e.Journal)
	}
	if len(e.Tags) > 0 {
		fmt.Fprintf(&b, "  tags: %s\n", strings.Join(e.Tags, ", "))
	}
	if e.Status != "" {
		fmt.Fprintf(&b, "  status: %s\n", e.Status)
	}
	if names := projectNames(e); len(names) > 0 {
		fmt.Fprintf(&b, "  in projects: %s\n", strings.Join(names, ", "))
	}
	return b.String()
}

func projectNames(e index.Entry) []string {
	var out []string
	for _, u := range e.UsedIn {
		out = append(out, projectOf(u))
	}
	return out
}

func mcpSearch(entries []index.Entry, query string, limit int) string {
	if limit <= 0 {
		limit = 20
	}
	terms := strings.Fields(strings.ToLower(query))
	type hit struct {
		e       index.Entry
		score   int
		snippet string
	}
	var hits []hit
	for _, e := range entries {
		if len(terms) == 0 {
			hits = append(hits, hit{e: e})
			continue
		}
		meta := lowerMeta(e)
		score, inMeta := 0, 0
		for _, t := range terms {
			if strings.Contains(meta, t) {
				score += 10
				inMeta++
			}
		}
		snippet := ""
		if inMeta < len(terms) {
			body, _ := os.ReadFile(filepath.Join(e.LibraryPath, paper.FulltextFile))
			low := strings.ToLower(string(body))
			all := true
			for _, t := range terms {
				if n := strings.Count(low, t); n > 0 {
					score += min(n, 5)
				} else if !strings.Contains(meta, t) {
					all = false
				}
			}
			if !all {
				continue
			}
			// Show the passage around the rarest word: "glauert" says more
			// about why a paper matched than "model" does.
			best, fewest := "", -1
			for _, t := range terms {
				if n := strings.Count(low, t); n > 0 && (fewest < 0 || n < fewest) {
					best, fewest = t, n
				}
			}
			snippet = passage(string(body), low, best)
		}
		if score > 0 {
			hits = append(hits, hit{e, score, snippet})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) == 0 {
		return "Nothing in the library matches " + fmt.Sprintf("%q", query) + "."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d matching paper(s)", len(hits))
	if len(hits) > limit {
		fmt.Fprintf(&b, ", showing %d", limit)
		hits = hits[:limit]
	}
	b.WriteString(":\n\n")
	for _, h := range hits {
		b.WriteString(summaryLine(h.e))
		if h.snippet != "" {
			fmt.Fprintf(&b, "  matched in text: …%s…\n", h.snippet)
		}
	}
	return b.String()
}

// passage returns a little text around the first occurrence of term.
func passage(body, low, term string) string {
	i := strings.Index(low, term)
	if i < 0 {
		return ""
	}
	start, end := max(0, i-120), min(len(body), i+len(term)+120)
	return strings.Join(strings.Fields(body[start:end]), " ")
}

func bibOf(e index.Entry) string {
	raw, err := os.ReadFile(filepath.Join(e.LibraryPath, paper.BibFile))
	if err != nil {
		return "% no BibTeX stored for " + e.Title
	}
	return prettyBib(string(raw))
}

func mcpPaper(e index.Entry) string {
	var b strings.Builder
	b.WriteString(summaryLine(e))
	p, _ := paper.LoadInfo(e.LibraryPath)
	if p != nil {
		if p.DOI != "" {
			fmt.Fprintf(&b, "  doi: %s\n", p.DOI)
		}
		if p.ArxivID != "" {
			fmt.Fprintf(&b, "  arXiv: %s\n", p.ArxivID)
		}
		if p.URL != "" {
			fmt.Fprintf(&b, "  url: %s\n", p.URL)
		}
		if p.Rating > 0 {
			fmt.Fprintf(&b, "  rating: %d/5\n", p.Rating)
		}
		if len(p.Keywords) > 0 {
			fmt.Fprintf(&b, "  publisher keywords: %s\n", strings.Join(p.Keywords, ", "))
		}
		if p.Abstract != "" {
			fmt.Fprintf(&b, "\nAbstract:\n%s\n", strings.TrimSpace(p.Abstract))
		}
	}
	for _, dir := range append([]string{e.LibraryPath}, e.UsedIn...) {
		notes, err := os.ReadFile(filepath.Join(dir, paper.NotesFile))
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(notes))
		if strings.Count(text, "\n") == 0 && strings.HasPrefix(text, "#") {
			continue // only the seeded heading
		}
		where := "library"
		if dir != e.LibraryPath {
			where = projectOf(dir)
		}
		fmt.Fprintf(&b, "\nThe user's notes (%s):\n%s\n", where, text)
	}
	fmt.Fprintf(&b, "\nBibTeX:\n%s\n", bibOf(e))
	fmt.Fprintf(&b, "\nPDF: %s\n", filepath.Join(e.LibraryPath, paper.PDFFile))
	return b.String()
}

func mcpFulltext(e index.Entry, offset, max int) (string, error) {
	raw, err := os.ReadFile(filepath.Join(e.LibraryPath, paper.FulltextFile))
	if err != nil {
		return "", fmt.Errorf("no extracted text for %q; the PDF is at %s", e.Title,
			filepath.Join(e.LibraryPath, paper.PDFFile))
	}
	text := []rune(string(raw))
	if max <= 0 {
		max = 20000
	}
	max = min(max, 60000)
	offset = clampInt(offset, 0, len(text))
	end := min(len(text), offset+max)
	head := fmt.Sprintf("%s — characters %d to %d of %d", e.Title, offset, end, len(text))
	if end < len(text) {
		head += fmt.Sprintf("; continue with offset %d", end)
	}
	return head + "\n\n" + string(text[offset:end]), nil
}

func mcpProject(entries []index.Entry, dir string) string {
	root := projectRoot(dir)
	var b strings.Builder
	n := 0
	for _, e := range entries {
		for _, u := range e.UsedIn {
			if projectOf(u) != root {
				continue
			}
			n++
			b.WriteString(summaryLine(e))
			if notes, err := os.ReadFile(filepath.Join(u, paper.NotesFile)); err == nil {
				if t := strings.TrimSpace(string(notes)); strings.Contains(t, "\n") {
					fmt.Fprintf(&b, "  notes: %s\n", strings.ReplaceAll(t, "\n", "\n    "))
				}
			}
		}
	}
	if n == 0 {
		return fmt.Sprintf("No papers are filed in %s. search_papers covers the whole library.", root)
	}
	return fmt.Sprintf("%d paper(s) in %s:\n\n%s", n, root, b.String())
}

func mcpCitations(entries []index.Entry, e index.Entry, direction string) (string, error) {
	set, err := citations.Load(e.LibraryPath)
	if err != nil {
		set, err = citations.Fetch(e.DOI, e.ArxivID)
		if err != nil {
			return "", err
		}
		_ = citations.Save(e.LibraryPath, set)
	}
	list, label := set.References, "references"
	if direction == "cited_by" {
		list, label = set.CitedBy, "papers citing it"
	}
	owned := map[string]bool{}
	for _, o := range entries {
		if o.DOI != "" {
			owned[strings.ToLower(o.DOI)] = true
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d %s of %q, most cited first:\n\n", len(list), label, e.Title)
	for _, w := range list {
		mark := ""
		if w.DOI != "" && owned[strings.ToLower(w.DOI)] {
			mark = " [in the library]"
		}
		who := ""
		if len(w.Authors) > 0 {
			who = w.Authors[0]
			if len(w.Authors) > 1 {
				who += " et al."
			}
		}
		fmt.Fprintf(&b, "- %s (%s, %d)%s", w.Title, who, w.Year, mark)
		if w.DOI != "" {
			fmt.Fprintf(&b, " doi:%s", w.DOI)
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}
