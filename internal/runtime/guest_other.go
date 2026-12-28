//go:build !linux

package runtime

// GuestInit runs inside a microVM, which is always Linux.
func GuestInit() {}
