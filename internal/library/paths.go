// Package library manages the three places a paper can live: the inbox it is
// captured into, the library that holds the canonical copy, and the project
// directory you are working in.
package library

import (
	"os"
	"path/filepath"
)

// Root is the inbox: the single copy of everything you own. Projects hold
// hardlinks into it rather than copies of their own, so a paper exists once on
// disk however many chapters cite it.
//
// "Inbox" here means the complete, permanent collection, not a pile to empty.
// A paper attached to no project is not pending; it is simply unattached.
func Root() string {
	if v := os.Getenv("FETCHPAPER_LIBRARY"); v != "" {
		return v
	}
	// No fallback to the old "library" directory. Anything there predates this
	// design and is not worth carrying forward; point FETCHPAPER_LIBRARY at it
	// deliberately if you ever want it back.
	return filepath.Join(dataHome(), "fetchpaper", "inbox")
}

// IndexPath is the cache that makes search fast. Deleting it loses nothing.
//
// It lives inside the library it describes rather than at a fixed location, so
// that pointing FETCHPAPER_LIBRARY at a different store cannot leave you
// reading a stale index of the previous one.
func IndexPath() string {
	if v := os.Getenv("FETCHPAPER_INDEX"); v != "" {
		return v
	}
	return filepath.Join(Root(), ".index.json")
}

func home() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "."
}

func dataHome() string {
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		return v
	}
	return filepath.Join(home(), ".local", "share")
}
