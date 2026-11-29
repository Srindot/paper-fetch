//go:build !windows

package cli

import (
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/sys/unix"
)

// cellSize reports one cell's size in pixels, so a thumbnail can be laid out
// at its true aspect ratio. Terminals that do not report it get a typical
// ratio instead.
func cellSize() (w, h float64) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err == nil && ws.Xpixel > 0 && ws.Ypixel > 0 && ws.Col > 0 && ws.Row > 0 {
		return float64(ws.Xpixel) / float64(ws.Col), float64(ws.Ypixel) / float64(ws.Row)
	}
	return 9, 20
}

// loop waits on the keyboard with a short timeout, so that a resize, the
// background index filling in, or a thumbnail finishing all redraw on their
// own instead of waiting for the next keypress.
func (b *browser) loop() error {
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	defer signal.Stop(winch)

	fd := int(os.Stdin.Fd())
	buf := make([]byte, 512)
	b.render(true)

	for !b.quit {
		select {
		case <-winch:
			b.render(true)
			continue
		default:
		}

		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(fds, 80)
		if err != nil && err != unix.EINTR {
			return err
		}
		if n <= 0 || fds[0].Revents&unix.POLLIN == 0 {
			if b.changed.Swap(false) {
				b.liveReload()
			}
			if b.takeDirty() {
				b.render(false)
			}
			continue
		}

		m, err := os.Stdin.Read(buf)
		if err != nil || m == 0 {
			return nil
		}
		in := buf[:m]
		// A lone ESC is ambiguous: it is either the escape key or the first
		// byte of an arrow key whose remainder has not arrived yet. Give the
		// rest a moment before deciding.
		if m == 1 && in[0] == 0x1b {
			more := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
			if k, _ := unix.Poll(more, 30); k > 0 {
				if j, _ := os.Stdin.Read(buf[1:]); j > 0 {
					in = buf[:1+j]
				}
			}
		}
		b.keys(in)
		b.render(false)
	}
	return nil
}
