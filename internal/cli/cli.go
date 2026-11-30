// Package cli wires the commands together.
package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/srindot/paper-fetch/internal/extract"
	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
)

const Version = "0.1.0"

func usage() string {
	h := func(s string) string { return accent(s) }
	c := func(s string) string { return bold(s) }
	d := dim

	return "" +
		h("fetchpaper") + d(" — papers live with the work") + "\n\n" +
		d("usage: fetchpaper <command> [arguments]") + "\n\n" +
		h("  capture") + "\n" +
		"    " + c("serve") + d("                     listen for captures from the browser") + "\n" +
		"    " + c("service") + d(" install           wake on capture, sleep otherwise (systemd)") + "\n" +
		"    " + c("library") + d(" [terms]           browse everything you own — also: no arguments") + "\n" +
		d("                              hjkl move · o okular · l fields · y copy · ? keys") + "\n" +
		"    " + c("add") + d(" <terms>               attach a paper from the library to this directory") + "\n" +
		"    " + c("add") + d(" <url|doi|arxiv|file>  acquire one directly, then attach it") + "\n\n" +
		h("  read") + "\n" +
		"    " + c("show") + d(" [terms]              everything known about one paper") + "\n" +
		"    " + c("open") + d(" [terms]              open the PDF") + "\n" +
		"    " + c("notes") + d(" [terms]             edit your notes in $EDITOR") + "\n\n" +
		h("  organise") + "\n" +
		"    " + c("list") + d(" [terms] [-tag T] [-l]") + "\n" +
		"                              " + d("list papers") + "\n" +
		"    " + c("search") + d(" <terms>            search everything you own") + "\n" +
		"    " + c("tags") + d("                      every tag, by frequency") + "\n" +
		"    " + c("tag") + d(" <tag>... [-- dir]     add or remove tags (-tag removes)") + "\n" +
		"    " + c("status") + d("                    what is here, and whether serve is up") + "\n\n" +
		h("  remove") + "\n" +
		"    " + c("remove") + d(" <terms> [-y]       take a paper off this project's shelf") + "\n" +
		"    " + c("forget") + d(" <terms> [-y]       delete from the library; project copies stay") + "\n\n" +
		h("  maintain") + "\n" +
		"    " + c("contents") + d(" [dir]            refresh contents.md in a directory") + "\n" +
		"    " + c("export") + d(" [terms]            print BibTeX for matching papers") + "\n" +
		"    " + c("reindex") + d("                   rebuild the index from the filesystem") + "\n" +
		"    " + c("cleanup") + d("                   check papers, forget projects that are gone") + "\n\n" +
		h("  more") + "\n" +
		"    " + c("digest") + d(" [-cat cs.RO,…]     today's arXiv, ranked against your library") + "\n" +
		"    " + c("mcp") + d("                       serve the library to an AI assistant (MCP)") + "\n\n" +
		d("Two places. The library holds one copy of everything you own; a project holds") + "\n" +
		d("hardlinks to it, plus your notes. Metadata and PDFs come from the browser") + "\n" +
		d("extension, so capture works wherever you are already signed in.") + "\n\n" +
		d("  FETCHPAPER_LIBRARY   where the library lives") + "\n" +
		d("  FETCHPAPER_COLOR     never | always") + "\n"
}

// Main dispatches a command and returns a process exit code.
func Main(args []string) int {
	// The library used to be called the inbox. Move it once, quietly; say so
	// only if it happened, and carry on regardless, since the old directory is
	// still intact if the rename failed.
	if moved, err := library.Migrate(); moved {
		_ = index.Refresh()
		fmt.Fprintf(os.Stderr, "%s %s\n", ok(gCheck()), secondary("moved your inbox to "+shortenPath(library.Root())))
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", bad(gWarn()), err)
	}

	if len(args) == 0 || !map[string]bool{"help": true, "--help": true, "-h": true, "version": true,
		"--version": true, "-v": true, "serve": true, "service": true}[args[0]] {
		adoptCwd()
	}

	// With no arguments at all, show the library. Looking at what you have is
	// the commonest reason to run this, and a wall of help text is not an
	// answer to it.
	if len(args) == 0 {
		if err := cmdBrowse(nil); err != nil {
			fmt.Fprintf(os.Stderr, "%s %v\n", bad(gWarn()), err)
			return 1
		}
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	for i, a := range rest {
		if a == "-q" || a == "--quiet" {
			quiet = true
			rest = append(rest[:i:i], rest[i+1:]...)
			break
		}
	}

	var err error
	switch cmd {
	case "library", "lib", "l", "inbox", "i", "browse":
		err = cmdBrowse(rest)
	case "service":
		err = cmdService(rest)
	case "serve":
		err = requirePdftotext(func() error { return cmdServe(rest) })
	case "add", "a":
		err = requirePdftotext(func() error { return cmdAdd(rest) })
	case "list", "ls":
		err = cmdList(rest)
	case "search", "s":
		err = cmdSearch(rest)
	case "status", "st":
		err = cmdStatus(rest)
	case "show", "info":
		err = cmdShow(rest)
	case "open", "o":
		err = cmdOpen(rest)
	case "notes", "n":
		err = cmdNotes(rest)
	case "tags":
		err = cmdTags(rest)
	case "tag":
		err = cmdTag(rest)
	case "export":
		err = cmdExport(rest)
	case "remove", "rm":
		err = cmdRemove(rest)
	case "forget":
		err = cmdForget(rest)
	case "contents", "toc":
		err = cmdContents(rest)
	case "reindex":
		err = cmdReindex(rest)
	case "cleanup", "doctor":
		err = cmdCleanup(rest)
	case "mcp":
		err = cmdMCP(rest)
	case "digest":
		err = cmdDigest(rest)
	case "version", "--version", "-v":
		fmt.Printf("fetchpaper %s\n", Version)
	case "help", "--help", "-h":
		fmt.Print(usage())
	default:
		fmt.Fprintf(os.Stderr, "%s unknown command %q\n\n%s", bad(gWarn()), cmd, usage())
		return 2
	}

	if err != nil {
		// Declining to file something is a decision, not a failure.
		if errors.Is(err, errSkipped) {
			fmt.Fprintf(os.Stderr, "%s\n", dim("skipped"))
			return 0
		}
		if !errors.Is(err, errSilent) && err.Error() != "" {
			fmt.Fprintf(os.Stderr, "%s %v\n", bad(gWarn()), err)
		}
		return 1
	}
	return 0
}

// requirePdftotext fails early with an actionable message rather than deep
// inside the pipeline.
func requirePdftotext(fn func() error) error {
	if !extract.Available() {
		warnf("pdftotext is not installed; text extraction will be skipped")
		warnf("install it with: sudo apt install poppler-utils")
	}
	return fn()
}

// startupNote is said in the browser's status line when it opens, for news
// that would otherwise scroll away under the full-screen view.
var startupNote string

// adoptCwd brings a cloned project's papers into the library; see adopt.go.
func adoptCwd() {
	cwd, err := os.Getwd()
	if err != nil {
		return
	}
	rep, err := adoptHere(cwd)
	if err != nil || !rep.any() {
		return
	}
	var parts []string
	if rep.Added > 0 {
		parts = append(parts, plural(rep.Added, "paper")+" added to your library")
	}
	if rep.Joined > 0 {
		parts = append(parts, plural(rep.Joined, "paper")+" you already had")
	}
	startupNote = "this project is now one of yours · " + strings.Join(parts, " · ")
	fmt.Fprintf(os.Stderr, "%s %s\n", ok(gCheck()), secondary(startupNote))
}
