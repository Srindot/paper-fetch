//go:build windows

package cli

import "os"

func cellSize() (w, h float64) { return 9, 20 }

// loop is the plain fallback: redraw after each keypress. Windows has no
// SIGWINCH, so a resize is picked up on the next key.
func (b *browser) loop() error {
	buf := make([]byte, 512)
	b.render(true)
	for !b.quit {
		m, err := os.Stdin.Read(buf)
		if err != nil || m == 0 {
			return nil
		}
		b.keys(buf[:m])
		if b.changed.Swap(false) {
			b.liveReload()
		}
		b.render(false)
	}
	return nil
}
