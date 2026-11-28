//go:build !windows

package cli

import "syscall"

// detachAttr puts a launched viewer in its own session, so it outlives the
// terminal and never receives the browser's ctrl-c.
func detachAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
