package cli

import (
	"encoding/base64"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/srindot/paper-fetch/internal/paper"
)

// First-page thumbnails, drawn with the kitty graphics protocol.
//
// A thumbnail is generated once with pdftoppm and kept beside the paper as
// thumb.png (see docs/STORAGE.md). Generation happens off the input path: the
// browser asks, gets nothing the first time, and redraws when the image lands.

const thumbFile = "thumb.png"

// graphicsOK reports whether the terminal speaks the kitty graphics protocol.
// tmux swallows it, so a tmux session is treated as a no.
func graphicsOK() bool {
	switch os.Getenv("FETCHPAPER_THUMBNAILS") {
	case "never", "no", "0":
		return false
	case "always":
		return true
	}
	if os.Getenv("TMUX") != "" {
		return false
	}
	if os.Getenv("KITTY_WINDOW_ID") != "" {
		return true
	}
	switch os.Getenv("TERM") {
	case "xterm-kitty", "xterm-ghostty":
		return true
	}
	return os.Getenv("TERM_PROGRAM") == "WezTerm"
}

type thumbs struct {
	mu      sync.Mutex
	ready   map[string]thumb
	pending map[string]bool
	jobs    chan string
	notify  func()
}

type thumb struct {
	path string
	w, h int // pixel size, for keeping the aspect ratio
}

func newThumbs(notify func()) *thumbs {
	t := &thumbs{
		ready:   map[string]thumb{},
		pending: map[string]bool{},
		jobs:    make(chan string, 256),
		notify:  notify,
	}
	for i := 0; i < 2; i++ {
		go t.worker()
	}
	return t
}

// get returns a ready thumbnail for a paper directory, queuing one if needed.
func (t *thumbs) get(dir string) (thumb, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if th, ok := t.ready[dir]; ok {
		return th, true
	}
	if th, ok := loadThumb(dir); ok {
		t.ready[dir] = th
		return th, true
	}
	if !t.pending[dir] {
		t.pending[dir] = true
		select {
		case t.jobs <- dir:
		default:
		}
	}
	return thumb{}, false
}

func (t *thumbs) worker() {
	for dir := range t.jobs {
		if err := renderThumb(dir); err == nil {
			if th, ok := loadThumb(dir); ok {
				t.mu.Lock()
				t.ready[dir] = th
				t.mu.Unlock()
				if t.notify != nil {
					t.notify()
				}
			}
		}
	}
}

// loadThumb accepts an existing thumbnail only if it is newer than the PDF.
func loadThumb(dir string) (thumb, bool) {
	p := filepath.Join(dir, thumbFile)
	ti, err := os.Stat(p)
	if err != nil {
		return thumb{}, false
	}
	if pi, err := os.Stat(filepath.Join(dir, paper.PDFFile)); err == nil && pi.ModTime().After(ti.ModTime()) {
		return thumb{}, false
	}
	f, err := os.Open(p)
	if err != nil {
		return thumb{}, false
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width == 0 || cfg.Height == 0 {
		return thumb{}, false
	}
	return thumb{path: p, w: cfg.Width, h: cfg.Height}, true
}

// renderThumb rasterises page one. It writes to a temporary name and renames,
// so a half-written PNG is never handed to the terminal.
func renderThumb(dir string) error {
	pdf := filepath.Join(dir, paper.PDFFile)
	if _, err := os.Stat(pdf); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "fetchpaper-thumb-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	base := filepath.Join(tmp, "page")
	cmd := exec.Command("pdftoppm", "-png", "-f", "1", "-l", "1",
		"-scale-to", "720", "-singlefile", pdf, base)
	if err := cmd.Run(); err != nil {
		return err
	}
	return os.Rename(base+".png", filepath.Join(dir, thumbFile))
}

// ── kitty graphics ──────────────────────────────────────────────────────────

// kittyPlace draws a PNG from disk at a cell position, scaled to a height in
// rows; kitty keeps the aspect ratio when only one dimension is given. q=2
// silences replies, which would otherwise arrive on stdin as keystrokes.
func kittyPlace(path string, row, col, rows int) string {
	enc := base64.StdEncoding.EncodeToString([]byte(path))
	return fmt.Sprintf("\x1b7\x1b[%d;%dH\x1b_Ga=T,t=f,f=100,r=%d,C=1,q=2;%s\x1b\\\x1b8",
		row, col, rows, enc)
}

// kittyClear removes every image this program has placed.
func kittyClear() string { return "\x1b_Ga=d,d=A,q=2\x1b\\" }
