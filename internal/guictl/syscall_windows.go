//go:build windows

package guictl

import "errors"

func rawKill(pid, sig int) error {
	return errors.New("rawKill not supported on windows")
}
