package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/srindot/paper-fetch/internal/library"
)

// Live updates. A capture arrives through `fetchpaper serve`, a separate
// process, and every capture ends by rewriting the index. The browser watches
// that one file and reloads when it changes, so a paper saved in the browser
// appears here without reopening anything. The same path picks up a retag or
// an attach made from another terminal.
//
// Polling a single stat several times a second costs nothing measurable and works on
// every platform, which is why this is not inotify.

func indexSignature() string {
	fi, err := os.Stat(library.IndexPath())
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d:%d", fi.ModTime().UnixNano(), fi.Size())
}

// watch runs for the life of the browser. It only raises flags: the reload
// itself happens on the input loop, which owns the browser's state.
//
// It also follows papers still arriving. While any are, it asks for a redraw
// every tick so their bars move; otherwise it costs one stat and one readdir.
func (b *browser) watch() {
	last := indexSignature()
	wasArriving := false
	for range time.Tick(120 * time.Millisecond) {
		if sig := indexSignature(); sig != last {
			last = sig
			b.changed.Store(true)
			b.dirty.Store(true)
		}
		list := readPending(time.Now())
		b.incoming.Store(&list)
		if len(list) > 0 || wasArriving {
			b.dirty.Store(true)
		}
		wasArriving = len(list) > 0
	}
}

func (b *browser) arriving() []pendingCapture {
	if p := b.incoming.Load(); p != nil {
		return *p
	}
	return nil
}

// liveReload is called from the input loop when the index has changed. It
// keeps your place, and says what arrived.
func (b *browser) liveReload() {
	// Never swap the list out from under a question you are being asked.
	if b.confirm != "" {
		b.changed.Store(true)
		return
	}

	before := map[string]bool{}
	for _, it := range b.all {
		before[it.e.LibraryPath] = true
	}
	// Sitting at the top of the library means you are watching for what comes
	// in, so the cursor follows a new arrival. Anywhere else you are reading
	// something, and the cursor stays where you left it.
	following := b.loc == paneLibrary && b.cursor == 0 && b.query == ""

	b.reload()

	var arrived []string
	var newest string
	for _, it := range b.all {
		if !before[it.e.LibraryPath] {
			arrived = append(arrived, it.e.Title)
			newest = it.e.LibraryPath
		}
	}
	if following && newest != "" {
		for i, idx := range b.shown {
			if b.all[idx].e.LibraryPath == newest {
				b.cursor = i
				break
			}
		}
	}
	switch len(arrived) {
	case 0:
		// A retag or an attach somewhere else: the list is fresh, nothing
		// needs announcing.
	case 1:
		b.say("arrived · " + clipText(arrived[0], 70))
	default:
		b.say(fmt.Sprintf("%d papers arrived · %s …", len(arrived), clipText(arrived[0], 50)))
	}
}
