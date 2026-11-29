package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/srindot/paper-fetch/internal/index"
)

// cmdRemove takes a paper off this project's shelf. The library keeps it, and so
// does every other project.
func cmdRemove(args []string) error {
	yes, terms := splitYes(args)
	if len(terms) == 0 {
		return fmt.Errorf("say which paper: fetchpaper remove <terms>")
	}
	cwd, _ := os.Getwd()
	project := projectRoot(cwd)

	ix, err := index.Load()
	if err != nil {
		return err
	}
	var hits []index.Entry
	var copies []string
	for _, e := range ix.Search(strings.Join(terms, " ")) {
		for _, u := range e.UsedIn {
			if projectOf(u) == project {
				hits, copies = append(hits, e), append(copies, u)
			}
		}
	}
	switch len(hits) {
	case 0:
		return fmt.Errorf("nothing in %s matches %q", filepath.Base(project), strings.Join(terms, " "))
	case 1:
	default:
		return manyMatch(hits, strings.Join(terms, " "))
	}

	e, dir := hits[0], copies[0]
	q := fmt.Sprintf("Remove %s from %s?", bold(clipText(e.Title, 60)), path(filepath.Base(project)))
	if n := notesWritten(dir); n > 0 {
		q += "\n  " + warn(fmt.Sprintf("its notes.md has %s, which will be deleted", plural(n, "line")))
	}
	if !yes && !confirmYN(q) {
		fmt.Println(secondary("Nothing changed."))
		return nil
	}
	if err := removeFromProject(e.LibraryPath, dir); err != nil {
		return err
	}
	fmt.Printf("%s removed from %s %s\n", ok(gCheck()), path(filepath.Base(project)),
		dim("— still in the library"))
	return nil
}

// cmdForget deletes a paper from the library. Project copies are hardlinks, so
// they keep working: the bytes live as long as any name points at them.
func cmdForget(args []string) error {
	yes, terms := splitYes(args)
	if len(terms) == 0 {
		return fmt.Errorf("say which paper: fetchpaper forget <terms>")
	}
	ix, err := index.Load()
	if err != nil {
		return err
	}
	hits := ix.Search(strings.Join(terms, " "))
	switch len(hits) {
	case 0:
		return fmt.Errorf("nothing in the library matches %q", strings.Join(terms, " "))
	case 1:
	default:
		return manyMatch(hits, strings.Join(terms, " "))
	}

	e := hits[0]
	q := fmt.Sprintf("Forget %s from the library?", bold(clipText(e.Title, 60)))
	if len(e.UsedIn) > 0 {
		q += "\n  " + secondary("these project copies stay:")
		for _, u := range e.UsedIn {
			q += "\n    " + path(tildeHome(u))
		}
	}
	if !yes && !confirmYN(q) {
		fmt.Println(secondary("Nothing changed."))
		return nil
	}
	if err := os.RemoveAll(e.LibraryPath); err != nil {
		return err
	}
	refreshIndex()
	fmt.Printf("%s forgotten from the library\n", ok(gCheck()))
	return nil
}

func splitYes(args []string) (bool, []string) {
	var out []string
	yes := false
	for _, a := range args {
		if a == "-y" || a == "--yes" {
			yes = true
			continue
		}
		out = append(out, a)
	}
	return yes, out
}

func manyMatch(hits []index.Entry, q string) error {
	fmt.Fprintf(os.Stderr, "%s %d papers match %q — be more specific:\n\n", warn(gWarn()), len(hits), q)
	for _, h := range hits {
		fmt.Fprintf(os.Stderr, "  %s %s\n", dim(gBullet()), clipText(h.Title, 70))
	}
	return errSilent
}

// confirmYN asks on the terminal and refuses without one, so a script can
// never delete something by accident.
func confirmYN(q string) bool {
	if !interactive() {
		fmt.Fprintln(os.Stderr, q)
		fmt.Fprintln(os.Stderr, dim("not a terminal — pass -y to confirm"))
		return false
	}
	fmt.Printf("%s %s ", q, dim("[y/N]"))
	ans, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(ans)), "y")
}
