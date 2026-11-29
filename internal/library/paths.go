// Package library knows where the library lives: the one permanent copy of
// every paper you own, which projects hardlink into.
package library

import (
	"os"
	"path/filepath"
)

// Root is the library: the single copy of everything you own. Projects hold
// hardlinks into it rather than copies of their own, so a paper exists once on
// disk however many chapters cite it.
//
// A paper attached to no project is not pending; it is simply unattached.
func Root() string {
	if v := os.Getenv("FETCHPAPER_LIBRARY"); v != "" {
		return v
	}
	return filepath.Join(dataHome(), "fetchpaper", "library")
}

// Migrate moves a library from the directory it had while it was called the
// inbox. It does nothing when a library already exists, so it never merges or
// overwrites anything, and nothing at all when FETCHPAPER_LIBRARY is set.
//
// Hardlinked project copies are unaffected by the move: they point at the same
// files, not at a path. The index is rebuilt from the filesystem afterwards.
func Migrate() (moved bool, err error) {
	if os.Getenv("FETCHPAPER_LIBRARY") != "" {
		return false, nil
	}
	old := filepath.Join(dataHome(), "fetchpaper", "inbox")
	if _, err := os.Stat(old); err != nil {
		return false, nil
	}
	if _, err := os.Lstat(Root()); err == nil {
		return false, nil
	}
	if err := os.Rename(old, Root()); err != nil {
		return false, err
	}
	return true, nil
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

// PendingDir holds one small file per capture whose document is still on its
// way from the browser, so the browser view can show it arriving. It is
// written by serve and only read by the browser; nothing in it is a paper.
func PendingDir() string {
	return filepath.Join(Root(), ".pending")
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
