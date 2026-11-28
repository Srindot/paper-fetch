// Package library manages the three places a paper can live: the inbox it is
// captured into, the library that holds the canonical copy, and the project
// directory you are working in.
package library

import (
	"os"
	"path/filepath"
)

// Root is the canonical store. Every paper ever added lives here exactly once.
func Root() string {
	if v := os.Getenv("FETCHPAPER_LIBRARY"); v != "" {
		return v
	}
	return filepath.Join(dataHome(), "fetchpaper", "library")
}

// Inbox is where the browser extension drops captures.
//
// Its location is dictated by a browser constraint, not by preference: an
// extension may only write inside the download directory. If that ever changes,
// the inbox can disappear without affecting anything downstream.
func Inbox() string {
	if v := os.Getenv("FETCHPAPER_INBOX"); v != "" {
		return v
	}
	return filepath.Join(home(), "Downloads", "paper-inbox")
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

// StatePath holds transient state such as the directory a session is armed to.
func StatePath() string {
	return filepath.Join(stateHome(), "fetchpaper")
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

func stateHome() string {
	if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return v
	}
	return filepath.Join(home(), ".local", "state")
}
