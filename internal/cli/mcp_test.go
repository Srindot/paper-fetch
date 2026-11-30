package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/paper"
)

// mcpSession sends requests through the real stdio loop and returns the
// replies by id.
func mcpSession(t *testing.T, cwd string, reqs ...string) map[float64]map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := serveMCP(strings.NewReader(strings.Join(reqs, "\n")+"\n"), &out, cwd); err != nil {
		t.Fatal(err)
	}
	replies := map[float64]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON on stdout: %q", line)
		}
		replies[m["id"].(float64)] = m
	}
	return replies
}

func toolText(t *testing.T, reply map[string]any) string {
	t.Helper()
	res, ok := reply["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result: %v", reply)
	}
	return res["content"].([]any)[0].(map[string]any)["text"].(string)
}

func call(id int, tool string, args string) string {
	return `{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `}}`
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestMCPServesTheLibrary(t *testing.T) {
	project := sandbox(t)
	dir, p := capture(t, project, "cited for the welding failure modes")
	os.WriteFile(filepath.Join(dir, paper.FulltextFile), []byte("Intro. Oxy-acetylene welding of steel tubing was found to be reliable."), 0o644)
	paper.SetTags(dir, []string{"welding"})
	refreshIndex()
	id := filepath.Base(dir)

	r := mcpSession(t, project,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		call(3, "search_papers", `{"query":"acetylene"}`),
		call(4, "get_paper", `{"id":"`+id+`"}`),
		call(5, "read_fulltext", `{"id":"`+p.CiteKey()+`","max_chars":20}`),
		call(6, "list_project", `{}`),
		call(7, "add_tags", `{"id":"`+id+`","tags":["history"]}`),
		call(8, "get_paper", `{"id":"nonsense"}`),
		`{"jsonrpc":"2.0","id":9,"method":"no/such"}`,
		call(10, "add_tags", `{"id":"doi:","tags":["wrong"]}`),
	)

	init := r[1]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-06-18" || init["serverInfo"].(map[string]any)["name"] != "fetchpaper" {
		t.Errorf("initialize = %v", init)
	}
	if len(r) != 10 {
		t.Errorf("replies = %d; a notification must get none", len(r))
	}
	tools := r[2]["result"].(map[string]any)["tools"].([]any)
	if len(tools) < 7 {
		t.Errorf("tools = %d", len(tools))
	}

	if s := toolText(t, r[3]); !strings.Contains(s, id) || !strings.Contains(s, "matched in text") {
		t.Errorf("full-text search:\n%s", s)
	}
	if s := toolText(t, r[4]); !strings.Contains(s, "@") || !strings.Contains(s, "welding failure modes") {
		t.Errorf("get_paper should carry BibTeX and the notes:\n%s", s)
	}
	if s := toolText(t, r[5]); !strings.Contains(s, "continue with offset 20") {
		t.Errorf("read_fulltext by cite key, chunked:\n%s", s)
	}
	if s := toolText(t, r[6]); !strings.Contains(s, "1 paper(s)") {
		t.Errorf("list_project:\n%s", s)
	}
	if s := toolText(t, r[7]); !strings.Contains(s, "welding, history") {
		t.Errorf("add_tags:\n%s", s)
	}
	if res := r[8]["result"].(map[string]any); res["isError"] != true {
		t.Errorf("an unknown paper should be a tool error the model can read: %v", res)
	}
	if res := r[10]["result"].(map[string]any); res["isError"] != true {
		t.Errorf("an empty id must not pick some paper: %v", res)
	}
	if r[9]["error"] == nil {
		t.Error("an unknown method should be a protocol error")
	}
}
