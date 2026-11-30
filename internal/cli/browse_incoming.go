package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/library"
)

// Papers on their way in. When you press save, the extension sends the
// paper's details at once, then downloads the PDF inside the browser and only
// hands it over when the download is complete. From a slow publisher that can
// take most of a minute, during which the paper exists nowhere yet: by the
// rule that no document means no paper, nothing is in the library.
//
// serve leaves a marker for each such capture (see trackPending), and the
// browser shows it at the top of the library with a moving bar. The bar is
// honest about what is known: the browser never reports how far its download
// has got, so it shows activity and elapsed time, not a percentage.

// pendingStale is when a marker stops being believed: well past the time a
// capture may stay incomplete before serve gives up on it.
const pendingStale = 3 * time.Minute

// readPending lists captures still arriving, oldest first.
func readPending(now time.Time) []pendingCapture {
	dir := library.PendingDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []pendingCapture
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var pc pendingCapture
		if json.Unmarshal(raw, &pc) != nil || pc.Title == "" {
			continue
		}
		if now.Sub(pc.Started) > pendingStale {
			continue
		}
		out = append(out, pc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.Before(out[j].Started) })
	return out
}

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// drawIncoming paints one row per arriving paper and returns how many rows it
// used.
func (b *browser) drawIncoming(c *canvas, r rect, list []pendingCapture) int {
	now := time.Now()
	n := 0
	for _, pc := range list {
		if n >= r.h-1 {
			break
		}
		y := r.y + n
		limit := r.x + r.w - 1
		age := max(0, now.Sub(pc.Started)) // the clock may have stepped back

		frame := int(age / (90 * time.Millisecond))
		icon, iconSt := spinner[frame%len(spinner)], fgb(gold)
		if !unicodeOK {
			icon = `|/-\`[frame%4 : frame%4+1]
		}
		if pc.Arrived {
			icon, iconSt = b.g().pdf, fgb(foam)
		}
		x := c.put(r.x+1, y, icon, iconSt, limit)
		x = c.put(x, y, " ", fgs(text), limit)

		// Right side: the bar, then the time.
		label := fmt.Sprintf("%ds", int(age.Seconds()))
		if pc.Arrived {
			label = "filing"
		}
		barW := 14
		if r.w < 50 {
			barW = 8
		}
		right := barW + 1 + textWidth(label)
		room := limit - x - right - 2
		if room < 8 {
			// Too narrow for a bar: the spinner and the title will do.
			barW, right = 0, textWidth(label)
			room = limit - x - right - 2
		}
		c.put(x, y, clipText(pc.Title, room), style{fg: subtle, hasFg: true, italic: true}, limit)

		bx := limit - right
		if barW > 0 {
			drawSweep(c, bx, y, barW, age, pc.Arrived)
			bx += barW + 1
		}
		c.put(bx, y, label, fgs(muted), limit+1)
		n++
	}
	if n > 0 {
		// A hairline between what is arriving and what has arrived.
		c.put(r.x+1, r.y+n, strings.Repeat("┄", max(0, r.w-3)), fgs(highlight), r.x+r.w-1)
		n++
	}
	return n
}

// drawSweep is an indeterminate progress bar: a bright segment travelling
// along a dim track, full and steady once the document is in.
func drawSweep(c *canvas, x, y, w int, age time.Duration, done bool) {
	full, track := "━", "─"
	if !unicodeOK {
		full, track = "=", "-"
	}
	if done {
		c.put(x, y, strings.Repeat(full, w), fgs(foam), x+w)
		return
	}
	seg := max(3, w/4)
	period := w + seg
	head := int(age/(70*time.Millisecond)) % period
	for i := 0; i < w; i++ {
		st := fgs(highlight)
		ch := track
		if d := head - i; d >= 0 && d < seg {
			ch = full
			st = fgs(gold)
			if d == 0 {
				st = fgb(rose)
			}
		}
		c.put(x+i, y, ch, st, x+w)
	}
}
