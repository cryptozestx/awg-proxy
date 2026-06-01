//go:build !darwin && !linux

package dns

import (
	"awg-proxy/internal/platform"
	"context"
	"fmt"
)

func NewPlatformSystemDNSDiscovery(_ platform.CommandRunner) SystemDNSDiscovery {
	return func(context.Context) ([]string, error) {
		return nil, fmt.Errorf("system DNS discovery is not implemented on this platform")
	}
}
