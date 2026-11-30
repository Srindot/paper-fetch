package cli

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
)

// clipboardTools in preference order. Wayland first, then X, then macOS.
var clipboardTools = [][]string{
	{"wl-copy"},
	{"xclip", "-selection", "clipboard"},
	{"xsel", "--clipboard", "--input"},
	{"pbcopy"},
}

// toClipboard puts s on the system clipboard. With no clipboard tool — over
// SSH, typically — it falls back to OSC 52, which asks the terminal itself to
// set the clipboard and works across the connection.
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
	if interactive() {
		fmt.Fprintf(os.Stdout, "\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(s)))
		return "the terminal (OSC 52)", nil
	}
	return "", fmt.Errorf("no clipboard tool found — install wl-clipboard or xclip")
}

// fileToClipboard copies files rather than their paths, as text/uri-list, so
// pasting into a mail client, a chat or a file manager attaches the PDF.
func fileToClipboard(paths []string) (string, error) {
	var uris []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		uris = append(uris, (&url.URL{Scheme: "file", Path: p}).String())
	}
	list := strings.Join(uris, "\r\n") + "\r\n"
	for _, argv := range [][]string{
		{"wl-copy", "--type", "text/uri-list"},
		{"xclip", "-selection", "clipboard", "-t", "text/uri-list"},
	} {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Stdin = strings.NewReader(list)
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("%s: %w", argv[0], err)
		}
		return argv[0], nil
	}
	return "", fmt.Errorf("copying files needs wl-clipboard or xclip")
}
