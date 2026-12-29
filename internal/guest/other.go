//go:build !linux

package guest

// MicroVM runs inside a virtual machine, which is always Linux.
func MicroVM() {}

// Confidential runs inside a virtual machine, which is always Linux.
func Confidential() {}
