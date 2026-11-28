//go:build !windows

package index

import (
	"os"
	"path/filepath"
	"syscall"

	"github.com/srindot/paper-fetch/internal/library"
)

// lock takes an exclusive advisory lock beside the index, so a browser
// capture and a terminal command never interleave a read-modify-write. The
// kernel drops it if the process dies, so a crash cannot leave it stuck.
func lock() (func(), error) {
	path := library.IndexPath() + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
