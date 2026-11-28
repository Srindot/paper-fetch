// Package cli wires the commands together.
package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/srindot/paper-fetch/internal/extract"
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
		"    " + c("add") + d(" [url|doi|arxiv|file]  file a paper into the current directory") + "\n" +
		d("                              with no argument, pick from inbox and library") + "\n" +
		"    " + c("inbox") + d("                     captures waiting to be filed") + "\n\n" +
		h("  read") + "\n" +
		"    " + c("show") + d(" [terms]              everything known about one paper") + "\n" +
		"    " + c("open") + d(" [terms]              open the PDF") + "\n" +
		"    " + c("notes") + d(" [terms]             edit your notes in $EDITOR") + "\n\n" +
		h("  organise") + "\n" +
		"    " + c("list") + d(" [terms] [-tag T] [-l] list papers") + "\n" +
		"    " + c("search") + d(" <terms>            search the whole library") + "\n" +
		"    " + c("tags") + d("                      every tag, by frequency") + "\n" +
		"    " + c("tag") + d(" <tag>... [-- dir]     add or remove tags (-tag removes)") + "\n" +
		"    " + c("status") + d("                    what is here, what is pending") + "\n\n" +
		h("  maintain") + "\n" +
		"    " + c("fix") + d(" [terms]               re-identify a paper filed badly") + "\n" +
		"    " + c("contents") + d(" [dir]            refresh contents.md in a directory") + "\n" +
		"    " + c("export") + d(" [terms]            print BibTeX for matching papers") + "\n" +
		"    " + c("reindex") + d("                   rebuild the index from the filesystem") + "\n" +
		"    " + c("doctor") + d("                    report papers needing attention") + "\n\n" +
		d("Papers are filed into the directory you run the command in. The library keeps") + "\n" +
		d("one canonical copy; projects get their own copy plus notes.") + "\n\n" +
		d("  FETCHPAPER_LIBRARY   where the canonical copies live") + "\n" +
		d("  FETCHPAPER_INBOX     where captures arrive") + "\n" +
		d("  FETCHPAPER_COLOR     never | always") + "\n"
}

// Main dispatches a command and returns a process exit code.
func Main(args []string) int {
	if len(args) == 0 {
		fmt.Print(usage())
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
	case "serve":
		err = requirePdftotext(func() error { return cmdServe(rest) })
	case "add", "a":
		err = requirePdftotext(func() error { return cmdAdd(rest) })
	case "inbox", "i":
		err = cmdInbox(rest)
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
	case "fix":
		err = cmdFix(rest)
	case "contents", "toc":
		err = cmdContents(rest)
	case "reindex":
		err = cmdReindex(rest)
	case "doctor":
		err = cmdDoctor(rest)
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
