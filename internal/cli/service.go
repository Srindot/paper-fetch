package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/srindot/paper-fetch/internal/connector"
)

// The connector as a systemd user service that is never resident: systemd
// listens on the port and starts `fetchpaper serve` only when the browser
// connects, and serve exits again after a few idle minutes. Wake on capture,
// sleep afterwards.

const socketUnit = `[Unit]
Description=fetchpaper connector socket — wakes fetchpaper when the browser saves a paper

[Socket]
ListenStream=%s
Accept=no

[Install]
WantedBy=sockets.target
`

const serviceUnit = `[Unit]
Description=fetchpaper connector
Requires=fetchpaper.socket
After=fetchpaper.socket

[Service]
ExecStart=%s serve --idle 5m
%s
`

func unitDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "systemd", "user")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "systemd", "user")
}

func cmdService(args []string) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("the service uses systemd; on %s run `fetchpaper serve` in a terminal", runtime.GOOS)
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return fmt.Errorf("systemctl not found; run `fetchpaper serve` in a terminal instead")
	}
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "install":
		return serviceInstall()
	case "uninstall", "remove":
		return serviceUninstall()
	case "status":
		return serviceStatus()
	}
	return fmt.Errorf("usage: fetchpaper service [install|uninstall|status]")
}

func serviceInstall() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	// A unit pointing into a build directory breaks the first time it is
	// cleaned; point at the installed copy.
	if strings.Contains(exe, string(filepath.Separator)+"go-build") {
		return fmt.Errorf("run this from the installed binary (make install), not go run")
	}

	env := ""
	if lib := os.Getenv("FETCHPAPER_LIBRARY"); lib != "" {
		env = "Environment=FETCHPAPER_LIBRARY=" + lib
	}

	dir := unitDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "fetchpaper.socket"),
		[]byte(fmt.Sprintf(socketUnit, connector.Addr)), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "fetchpaper.service"),
		[]byte(fmt.Sprintf(serviceUnit, exe, env)), 0o644); err != nil {
		return err
	}

	for _, argv := range [][]string{
		{"--user", "daemon-reload"},
		{"--user", "enable", "--now", "fetchpaper.socket"},
	} {
		if out, err := exec.Command("systemctl", argv...).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %v\n%s", strings.Join(argv, " "), err, out)
		}
	}

	fmt.Printf("%s %s\n", ok(gCheck()), bold("fetchpaper now wakes when your browser saves a paper"))
	fmt.Printf("  %s %s\n", dim("socket "), path(connector.Addr))
	fmt.Printf("  %s %s\n", dim("runs   "), path(exe))
	fmt.Printf("  %s %s\n", dim("sleeps "), secondary("after 5 minutes without a request"))
	fmt.Printf("  %s %s\n", dim("units  "), path(tildeHome(dir)))
	fmt.Printf("  %s %s\n", dim("logs   "), secondary("journalctl --user -u fetchpaper"))
	return nil
}

func serviceUninstall() error {
	_ = exec.Command("systemctl", "--user", "disable", "--now", "fetchpaper.socket").Run()
	_ = exec.Command("systemctl", "--user", "stop", "fetchpaper.service").Run()
	dir := unitDir()
	for _, f := range []string{"fetchpaper.socket", "fetchpaper.service"} {
		_ = os.Remove(filepath.Join(dir, f))
	}
	_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	fmt.Printf("%s %s\n", ok(gCheck()), "service removed — run `fetchpaper serve` by hand from now on")
	return nil
}

func serviceStatus() error {
	state := func(unit string) string {
		out, _ := exec.Command("systemctl", "--user", "is-active", unit).Output()
		return strings.TrimSpace(string(out))
	}
	sock, svc := state("fetchpaper.socket"), state("fetchpaper.service")
	label := func(s string) string {
		switch s {
		case "active", "listening":
			return ok(s)
		case "inactive":
			return secondary("asleep")
		}
		return warn(s)
	}
	if sock == "" || sock == "inactive" {
		fmt.Printf("%s %s\n", secondary("not installed"), dim("— fetchpaper service install"))
		return nil
	}
	fmt.Printf("  %s %s\n", dim("socket "), label(sock))
	fmt.Printf("  %s %s\n", dim("server "), label(svc))
	return nil
}
