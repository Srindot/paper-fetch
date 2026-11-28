package index

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func seedLibrary(t *testing.T, n int) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("FETCHPAPER_LIBRARY", root)
	t.Setenv("FETCHPAPER_INDEX", "")
	for i := 0; i < n; i++ {
		dir := filepath.Join(root, fmt.Sprintf("P%02d", i))
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "info.yaml"),
			[]byte(fmt.Sprintf("id: id%02d\ntitle: Paper %d\n", i, i)), 0o644)
	}
	return root
}

// A capture served by systemd and a command in a terminal are separate
// processes. Readers must never see a half-written index, and no reader may
// ever be handed an empty one while papers exist.
func TestConcurrentRefreshAndLoad(t *testing.T) {
	seedLibrary(t, 12)
	if err := Refresh(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 200)
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); errs <- Refresh() }()
		go func() {
			defer wg.Done()
			ix, err := Load()
			if err == nil && len(ix.Entries) != 12 {
				err = fmt.Errorf("reader saw %d entries, want 12", len(ix.Entries))
			}
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

// A corrupt cache used to load as empty, and the next save wrote the
// emptiness back over a perfectly good library.
func TestCorruptIndexIsRebuiltNotEmptied(t *testing.T) {
	root := seedLibrary(t, 3)
	os.WriteFile(filepath.Join(root, ".index.json"), []byte("{not json"), 0o644)
	ix, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(ix.Entries) != 3 {
		t.Errorf("entries = %d, want 3 rebuilt from disk", len(ix.Entries))
	}
}
