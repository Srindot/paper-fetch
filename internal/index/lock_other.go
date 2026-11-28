//go:build windows

package index

// lock is a no-op on Windows; the atomic rename in Save still guarantees a
// reader never sees a half-written index.
func lock() (func(), error) { return func() {}, nil }
