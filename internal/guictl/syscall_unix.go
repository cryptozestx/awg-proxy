//go:build !windows

package guictl

import "syscall"

func rawKill(pid, sig int) error {
	return syscall.Kill(pid, syscall.Signal(sig))
}
