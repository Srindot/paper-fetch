package cli

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/srindot/paper-fetch/internal/paper"
)

// clipboardTools in preference order. Wayland first, then X, then macOS.
var clipboardTools = [][]string{
	{"wl-copy"},
	{"xclip", "-selection", "clipboard"},
	{"xsel", "--clipboard", "--input"},
	{"pbcopy"},
}

// toClipboard puts s on the system clipboard, reporting which tool did it.
func toClipboard(s string) (string, error) {
	for _, argv := range clipboardTools {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin = strings.NewReader(s)
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("%s: %w", argv[0], err)
		}
		return argv[0], nil
	}
	return "", fmt.Errorf("no clipboard tool found — install wl-clipboard or xclip")
}

// citation renders "Title — Authors", the form you paste into prose.
func citation(p *paper.Paper) string {
	if len(p.Authors) == 0 {
		return p.Title
	}
	return p.Title + " — " + p.AuthorLine()
}
